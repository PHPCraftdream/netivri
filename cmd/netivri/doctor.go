package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/subscription"
)

// doctorStatus values of a check.
const (
	doctorOK   = "ok"
	doctorWarn = "warn"
	doctorFail = "fail"
)

// doctorLogWindow is how far back the log check looks.
const doctorLogWindow = time.Hour

// doctorCheck is one entry of the doctor document.
type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// doctorSummary counts the checks by status.
type doctorSummary struct {
	Ok   int `json:"ok"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// doctorNow is a seam for tests: the time the checks read as now.
var doctorNow = func() time.Time { return time.Now().UTC() }

// doctorListen is a seam for tests: it reports whether the address can be
// bound right now. The default binds and closes a real listener.
var doctorListen = func(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

// runDoctor implements `doctor`: one pass of independent checks, one document
// on stdout, and DOCTOR_FAILED (exit 7) when a check failed. It never talks
// to anything but the local angel and the local port, and never prints a
// subscription URL, a password or a hash.
func runDoctor(args []string, stdout io.Writer) error {
	home, homeSource, rest, err := parseHomeArgsFrom("doctor", args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return cli.Usage("doctor: unexpected argument %q", rest[0])
	}
	checks := doctorRun(home)
	summary := doctorSummary{}
	for _, c := range checks {
		switch c.Status {
		case doctorFail:
			summary.Fail++
		case doctorWarn:
			summary.Warn++
		default:
			summary.Ok++
		}
	}
	// stdout always carries the document; the error (if any) goes to stderr.
	cli.Success(stdout, map[string]any{"checks": checks, "summary": summary, "home": home, "home_source": homeSource})
	if summary.Fail > 0 {
		return &cli.Error{
			Code:    "DOCTOR_FAILED",
			Message: fmt.Sprintf("%d check(s) failed", summary.Fail),
			Hint:    "see the failed checks above",
			Exit:    cli.ExitCheckFailed,
		}
	}
	return nil
}

// doctorContext carries what the checks share: the state directory, the
// loaded configuration and the angel probe result.
type doctorContext struct {
	home     string
	cfg      *config.Config
	cfgIssue string // why the configuration could not be used, "" when fine
	now      time.Time
	angelUp  bool
	// angelOld is the probe error of a running angel of another build.
	angelOld string
	status   angel.Status
	health   map[string]angel.NodeHealth // live node health by label, when the angel runs
}

// doctorRun performs every check once, in document order.
func doctorRun(home string) []doctorCheck {
	d := &doctorContext{home: home, now: doctorNow()}
	d.probeAngel()
	checks := make([]doctorCheck, 0, 4+len(d.cfgAccounts()))
	checks = append(checks, d.checkConfig(), d.checkAngel(), d.checkListen(), d.checkSubscriptions())
	for i := range d.cfgAccounts() {
		checks = append(checks, d.checkAccount(&d.cfg.Accounts[i]))
	}
	checks = append(checks, d.checkServers()...)
	checks = append(checks, d.checkHops()...)
	return append(checks, d.checkLog())
}

// cfgAccounts returns the configured accounts; empty when the configuration
// could not be loaded.
func (d *doctorContext) cfgAccounts() []config.Account {
	if d.cfg == nil {
		return nil
	}
	return d.cfg.Accounts
}

// probeAngel asks the local control channel once; any failure means down.
func (d *doctorContext) probeAngel() {
	ctx, cancel := context.WithTimeout(context.Background(), angel.ProbeTimeout)
	defer cancel()
	_, st, err := angelProbeLive(ctx, d.home)
	if errors.Is(err, angel.ErrStatusShape) {
		d.angelOld = err.Error()
		return
	}
	if err != nil {
		return
	}
	d.angelUp = true
	d.status = st
	d.health = make(map[string]angel.NodeHealth)
	if st.Warm != nil {
		for _, n := range st.Warm.Nodes {
			if n.Label != "" {
				d.health[n.Label] = n
			}
		}
	}
}

// checkConfig loads config.ktav with the same loader as every command; the
// message names the bad key, never a secret.
func (d *doctorContext) checkConfig() doctorCheck {
	cfg, err := loadConfig(d.home)
	if err != nil {
		var ce *cli.Error
		if errors.As(err, &ce) {
			d.cfgIssue = ce.Message
		} else {
			d.cfgIssue = err.Error()
		}
		return doctorCheck{"config", doctorFail, d.cfgIssue}
	}
	d.cfg = cfg
	return doctorCheck{"config", doctorOK, "config.ktav loaded and valid"}
}

func (d *doctorContext) reloadErrorDetail() string {
	if d.status.Reload == nil || d.status.Reload.LastError == "" {
		return ""
	}
	var secrets []string
	if d.cfg != nil {
		secrets = append(secrets, d.cfg.Auth.Password)
		secrets = append(secrets, d.cfg.Chain.PreSOCKS5...)
		secrets = append(secrets, d.cfg.Chain.PostSOCKS5...)
		for _, account := range d.cfg.Accounts {
			secrets = append(secrets, account.Password)
			secrets = append(secrets, account.PreSOCKS5...)
			secrets = append(secrets, account.PostSOCKS5...)
		}
		for _, sub := range d.cfg.Subscriptions {
			secrets = append(secrets, sub.URL, sub.Via)
			secrets = append(secrets, sub.PreSOCKS5...)
			secrets = append(secrets, sub.PostSOCKS5...)
		}
		for _, server := range d.cfg.Servers {
			for _, value := range server.Params {
				secrets = append(secrets, value)
			}
		}
	}
	return redactProviderSecrets(d.status.Reload.LastError, secrets...)
}

// checkAngel reports the running angel, or a plain warn.
func (d *doctorContext) checkAngel() doctorCheck {
	if d.angelUp {
		if d.status.Core == "down" {
			message := "angel is running but its core is down"
			if detail := d.reloadErrorDetail(); detail != "" {
				message += ": " + detail
			}
			return doctorCheck{"angel", doctorFail, message}
		}
		return doctorCheck{"angel", doctorOK, fmt.Sprintf("running, pid %d, uptime %ds", d.status.PID, uptimeSeconds(d.status.StartedAt))}
	}
	if d.angelOld != "" {
		return doctorCheck{"angel", doctorFail, d.angelOld}
	}
	return doctorCheck{"angel", doctorWarn, "angel is not running"}
}

// checkListen reports the running angel's listen address, or, when nothing
// runs, whether the configured port is free (a local probe only).
func (d *doctorContext) checkListen() doctorCheck {
	if d.angelUp {
		if d.status.Core == "down" {
			return doctorCheck{"listen", doctorFail, "angel core is down"}
		}
		return doctorCheck{"listen", doctorOK, "listen " + d.status.Listen + ", allowed_clients " + allowedClientsLabel(d.status.AllowedClients)}
	}
	if d.angelOld != "" {
		return doctorCheck{"listen", doctorWarn, "not checked: the running angel is another netivri build"}
	}
	if d.cfgIssue != "" {
		return doctorCheck{"listen", doctorWarn, "not checked: the configuration is invalid"}
	}
	bind, port := d.cfg.Listen.Bind, d.cfg.Listen.Port
	addr := net.JoinHostPort(bind, strconv.Itoa(port))
	if port == 0 {
		return doctorCheck{"listen", doctorOK, "configured port is 0 (any free port)"}
	}
	if err := doctorListen(addr); err != nil {
		return doctorCheck{"listen", doctorWarn, addr + " is taken"}
	}
	return doctorCheck{"listen", doctorOK, addr + " is free"}
}

// checkSubscriptions reads the stored snapshots: one must exist per
// configured subscription and not be older than twice the update interval
// (skipped when the interval is "off"). It also fails when an account names
// a subscription that is not configured; that part is config level and runs
// even when the angel is down.
func (d *doctorContext) checkSubscriptions() doctorCheck {
	if d.cfgIssue != "" {
		return doctorCheck{"subscriptions", doctorWarn, "not checked: the configuration is invalid"}
	}
	known := make(map[string]bool, len(d.cfg.Subscriptions))
	for _, s := range d.cfg.Subscriptions {
		known[s.Name] = true
	}
	interval, refreshOn := d.cfg.Fetch.Interval()
	limit := 2 * interval
	store := subscription.NewStore(filepath.Join(d.home, "subscriptions"))
	var reasons []string
	status := doctorOK
	for _, s := range d.cfg.Subscriptions {
		snap, err := store.Load(s.Name)
		switch {
		case errors.Is(err, os.ErrNotExist):
			reasons = append(reasons, "snapshot of "+s.Name+" is not stored; run netivri sub update")
			status = doctorWarn
		case err != nil:
			reasons = append(reasons, "snapshot of "+s.Name+" cannot be read")
			status = doctorWarn
		case snap.FetchedAt.IsZero():
			reasons = append(reasons, "snapshot of "+s.Name+" has no fetch time, its age is unknown")
			status = doctorWarn
		case refreshOn && d.now.Sub(snap.FetchedAt) > limit:
			reasons = append(reasons, fmt.Sprintf("snapshot of %s is %s old (update interval %s)",
				s.Name, d.now.Sub(snap.FetchedAt).Truncate(time.Second), interval))
			status = doctorWarn
		}
	}
	for _, a := range d.cfgAccounts() {
		providers, _ := routeLists(a)
		for _, p := range providers {
			if !known[p] {
				reasons = append(reasons, "account "+a.Login+": provider "+p+" is not a configured subscription")
				status = doctorFail
			}
		}
	}
	if len(reasons) == 0 {
		detail := "every configured subscription has a usable snapshot"
		if len(d.cfg.Subscriptions) == 0 {
			detail = "no subscriptions configured"
		}
		return doctorCheck{"subscriptions", doctorOK, detail}
	}
	return doctorCheck{"subscriptions", status, strings.Join(reasons, "; ")}
}

// checkAccount checks one account's route: at least one stored node always,
// and, with a running angel, a live node in the first tier that has nodes
// (a warn when only a later tier is alive, a fail when none is). Without a
// angel the node count stands and the liveness part is a warn.
func (d *doctorContext) checkAccount(a *config.Account) doctorCheck {
	name := "account " + a.Login
	providers, countries := routeLists(*a)
	if a.Exit == "direct" {
		return d.exitDirectAccountCheck(a)
	}
	if proxyRoute(*a) {
		return doctorCheck{name, doctorOK, "through its pre proxies"}
	}
	if len(providers) == 0 && len(countries) == 0 {
		return doctorCheck{name, doctorOK, "direct"}
	}
	if d.cfgIssue != "" {
		return doctorCheck{name, doctorWarn, "not checked: the configuration is invalid"}
	}
	tiers, err := accountShowTiers(d.home, d.cfg, *a)
	if err != nil {
		return doctorCheck{name, doctorWarn, "route not checked: " + err.Error()}
	}
	total := 0
	for _, t := range tiers {
		total += len(t.Nodes)
	}
	if total == 0 {
		var ne *cli.Error
		if !errors.As(noNodesError(providers, countries), &ne) {
			return doctorCheck{name, doctorFail, "no nodes available on the route"}
		}
		if anyTierUDP(tiers) {
			// The route's nodes were dropped because they dial UDP behind
			// the TCP-only pre chain; say so, not just "no nodes".
			ne.Message += "; " + udpPreChainReason
		}
		return doctorCheck{name, doctorFail, ne.Message}
	}
	first := -1
	for i, t := range tiers {
		if len(t.Nodes) > 0 {
			first = i
			break
		}
	}
	if !d.angelUp {
		return doctorCheck{name, doctorWarn, fmt.Sprintf("%d stored node(s); liveness not checked (angel is not running)", total)}
	}
	if !d.routeProbed(tiers) {
		return doctorCheck{name, doctorWarn, fmt.Sprintf("%d stored node(s); no probe data yet (the angel has not probed the route)", total)}
	}
	aliveIn := func(i int) int {
		n := 0
		for _, node := range tiers[i].Nodes {
			if h, ok := d.health[node.Label]; ok && nodeInService(h) {
				n++
			}
		}
		return n
	}
	tierName := func(i int) string {
		return tiers[i].Country + " (" + strings.Join(tiers[i].Providers, ",") + ")"
	}
	if n := aliveIn(first); n > 0 {
		detail := fmt.Sprintf("tier %d %s: %d/%d node(s) alive", tiers[first].Tier, tierName(first), n, len(tiers[first].Nodes))
		if fb := d.fallbackUse(a.Login, tiers); fb > 0 {
			detail += fmt.Sprintf("; %d connection(s) still on fallback tiers (new connections of a site go back after the better tier was up for 5 minutes)", fb)
		}
		return doctorCheck{name, doctorOK, detail}
	}
	for i := first + 1; i < len(tiers); i++ {
		if len(tiers[i].Nodes) == 0 {
			continue
		}
		if n := aliveIn(i); n > 0 {
			return doctorCheck{name, doctorWarn, fmt.Sprintf("no live node in tier %d %s; alive only in fallback tier %d %s",
				tiers[first].Tier, tierName(first), tiers[i].Tier, tierName(i))}
		}
	}
	return doctorCheck{name, doctorFail, "no live node on the route"}
}

// anyTierUDP reports whether any tier was skipped because its nodes
// dial UDP behind the TCP-only pre chain.
func anyTierUDP(tiers []accountShowTier) bool {
	for _, t := range tiers {
		if t.Skipped && t.Reason == udpPreChainReason {
			return true
		}
	}
	return false
}

func (d *doctorContext) exitDirectAccountCheck(a *config.Account) doctorCheck {
	name := "account " + a.Login
	detail := "exit: direct"
	public := false
	if d.angelUp {
		if host, _, err := net.SplitHostPort(d.status.Listen); err == nil {
			public = !isLoopbackHost(host)
		}
	} else if d.cfg != nil {
		public = !isLoopbackHost(d.cfg.Listen.Bind)
	}
	if public {
		detail += "; mixed proxy is bound to a non-loopback address"
	}
	var servedBy strings.Builder
	if d.cfg != nil {
		for _, server := range d.cfg.Servers {
			accounts := strings.Split(server.Accounts, ",")
			if strings.TrimSpace(server.Accounts) == "*" {
				accounts = accounts[:0]
				for _, configured := range d.cfg.Accounts {
					accounts = append(accounts, configured.Login)
				}
			}
			served := false
			for _, login := range accounts {
				if strings.TrimSpace(login) == a.Login {
					served = true
					break
				}
			}
			if !served {
				continue
			}
			bind := server.Bind
			if d.angelUp {
				for _, live := range d.status.Servers {
					if live.Name == server.Name {
						if host, _, err := net.SplitHostPort(live.Listen); err == nil {
							bind = host
						}
						break
					}
				}
			}
			if bind == "" {
				bind = "0.0.0.0"
			}
			if !isLoopbackHost(bind) {
				public = true
				servedBy.WriteString("; served by public/non-loopback server " + server.Name)
			}
		}
	}
	detail += servedBy.String()
	if public {
		return doctorCheck{name, doctorWarn, detail}
	}
	return doctorCheck{name, doctorOK, detail}
}

// nodeInService is whether new connections of an account can use the node: the
// routing state when the angel reports it (a node whose last probe failed once
// is still in service), the last probe otherwise.
func nodeInService(h angel.NodeHealth) bool {
	if h.Down != nil {
		return !*h.Down
	}
	return h.Alive
}

// fallbackUse counts the open connections of the account on nodes of the
// fallback tiers, from the live status.
func (d *doctorContext) fallbackUse(login string, tiers []accountShowTier) int {
	fallback := make(map[string]bool)
	for _, t := range tiers {
		if !t.Fallback {
			continue
		}
		for _, n := range t.Nodes {
			fallback[n.Label] = true
		}
	}
	count := 0
	for _, a := range d.status.Activity {
		if a.Login != login {
			continue
		}
		for _, n := range a.Nodes {
			if fallback[n.Node] {
				count += n.Connections
			}
		}
	}
	return count
}

// routeProbed reports whether the angel's warm-up knows any node of the
// route; before the first probe round a not-alive answer means nothing.
func (d *doctorContext) routeProbed(tiers []accountShowTier) bool {
	for _, t := range tiers {
		for _, n := range t.Nodes {
			if _, ok := d.health[n.Label]; ok {
				return true
			}
		}
	}
	return false
}

// checkLog reads the angel log for WARN and ERROR entries of the last hour.
// It reads the file, so it works while the angel runs and after it stopped;
// a missing log file is fine. Reports of a node going down are only counted:
// one flapping node would otherwise keep the check at warn, and the account
// checks already say whether the routes have live nodes.
func (d *doctorContext) checkLog() doctorCheck {
	q := angel.LogQuery{MinLevel: angel.LevelWarn, Since: d.now.Add(-doctorLogWindow)}
	all, _, err := angel.ReadLog(d.home, q)
	if errors.Is(err, os.ErrNotExist) {
		return doctorCheck{"log", doctorOK, "no log yet"}
	}
	if err != nil {
		return doctorCheck{"log", doctorWarn, "log cannot be read: " + err.Error()}
	}
	var entries []angel.LogEntry
	nodeDown := 0
	for _, e := range all {
		if e.Level == angel.LevelWarn && isNodeDownMessage(e.Message) {
			nodeDown++
			continue
		}
		entries = append(entries, e)
	}
	nodes := ""
	if nodeDown > 0 {
		nodes = fmt.Sprintf(" (besides %d node-down reports)", nodeDown)
	}
	if len(entries) == 0 {
		return doctorCheck{"log", doctorOK, "no warn or error entries in the last hour" + nodes}
	}
	return doctorCheck{"log", doctorWarn, fmt.Sprintf("%d warn/error entries in the last hour%s; newest: %s", len(entries), nodes, entries[len(entries)-1].Message)}
}

// isNodeDownMessage matches the angel's report of a route node going down,
// in the current form ("node {LABEL} (...) is down: {REASON}"), the one
// without a reason, the older one ("route node {LABEL} is down") and the
// summary of nodes going down together ("node burst: ...", "node outage: ...") and the warning
// about a node that keeps going down ("node {LABEL} (...) is flapping: ...").
func isNodeDownMessage(message string) bool {
	if strings.HasPrefix(message, "node burst:") || strings.HasPrefix(message, "node outage:") {
		return true
	}
	if strings.HasPrefix(message, "node ") && strings.Contains(message, " is flapping: ") {
		return true
	}
	if !strings.HasPrefix(message, "node ") && !strings.HasPrefix(message, "route node ") {
		return false
	}
	return strings.HasSuffix(message, " is down") || strings.Contains(message, " is down: ")
}
