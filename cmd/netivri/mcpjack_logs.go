package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/PHPCraftdream/netivri/internal/angel"
)

// The log tools of the mcp-jack server read the angel log of its state
// directory.

const (
	mcpJackLogTail    = 100
	mcpJackLogLimit   = 1000
	mcpJackSearchHits = 50
	mcpJackSearchMax  = 500
	mcpJackContextMax = 10
	// mcpJackMaxLine bounds one log line in an answer.
	mcpJackMaxLine = 4 << 10
)

func addMCPJackLogTools(s *server.MCPServer, home string) {
	level := func(byDefault string) mcp.ToolOption {
		return mcp.WithString("level", mcp.Description("Only this level and above: debug, info, warn or error (default "+byDefault+")"))
	}
	since := mcp.WithString("since", mcp.Description("Only the last period, such as 10m, 24h or 7d"))
	s.AddTool(mcp.NewTool(mcpJackToolPrefix+"log",
		mcp.WithDescription(`Read the log of the proxy, oldest first. Without "after" the newest entries are returned. To follow the log, pass the returned next as "after" in the next call; "more": true means that the answer stopped before the end.`),
		mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false), level("info"), since,
		mcp.WithInteger("tail", mcp.Description("Maximum number of entries (default 100)")),
		mcp.WithInteger("after", mcp.Description("Position returned as next: only entries written since")),
		mcp.WithString("contains", mcp.Description("Only messages with this text, any letter case"))),
		mcpJackLogHandler(home))
	s.AddTool(mcp.NewTool(mcpJackToolPrefix+"log_search",
		mcp.WithDescription("Search the whole log of the proxy, the rotated file included. Returns the newest matches in the order of the log and how many there are in all."),
		mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false), level("debug"), since,
		mcp.WithString("query", mcp.Required(), mcp.Description("Text to find in the messages; a regular expression with regex")),
		mcp.WithBoolean("regex", mcp.Description("The query is a Go regular expression")),
		mcp.WithBoolean("case_sensitive", mcp.Description("Letter case counts (default false)")),
		mcp.WithString("until", mcp.Description("Only entries older than this period, such as 1h")),
		mcp.WithInteger("limit", mcp.Description("Maximum number of matches (default 50, at most 500)")),
		mcp.WithInteger("context", mcp.Description("Entries shown around each match, at most 10"))),
		mcpJackLogSearchHandler(home))
}

type mcpJackLogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
	Cut     bool   `json:"cut,omitempty"`
}

func newMCPJackLogEntry(e angel.LogEntry) mcpJackLogEntry {
	out := mcpJackLogEntry{Time: logTime(e), Level: e.Level, Message: e.Message}
	if len(out.Message) > mcpJackMaxLine {
		end := mcpJackMaxLine
		for end > 0 && !utf8.RuneStart(out.Message[end]) {
			end--
		}
		out.Message, out.Cut = out.Message[:end], true
	}
	return out
}

func mcpJackLogEntries(entries []angel.LogEntry) []mcpJackLogEntry {
	out := make([]mcpJackLogEntry, len(entries))
	for i, e := range entries {
		out[i] = newMCPJackLogEntry(e)
	}
	return out
}

// containsFold matches messages with the text in any letter case; nil for no
// text.
func containsFold(text string) func(string) bool {
	if text == "" {
		return nil
	}
	lower := strings.ToLower(text)
	return func(message string) bool { return strings.Contains(strings.ToLower(message), lower) }
}

// fitNewest drops the oldest items until the answer fits, and reports whether
// it dropped any.
func fitNewest[T any](items []T) ([]T, bool) {
	const envelope = 1 << 10
	used, from := 0, len(items)
	for from > 0 {
		data, err := json.Marshal(items[from-1])
		if err != nil || used+2*len(data) > mcpJackMaxResult-envelope {
			break
		}
		used += 2 * len(data)
		from--
	}
	return items[from:], from > 0
}

func noLog(err error) *mcp.CallToolResult {
	if errors.Is(err, os.ErrNotExist) {
		return mcp.NewToolResultError("LOG_NOT_FOUND: there is no angel log yet")
	}
	return mcp.NewToolResultError("INTERNAL: read log: " + err.Error())
}

type mcpJackLogResult struct {
	Entries []mcpJackLogEntry `json:"entries"`
	Next    int64             `json:"next"`
	More    bool              `json:"more,omitempty"`
}

func mcpJackLogHandler(home string) server.ToolHandlerFunc {
	return func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		q, err := opsLogsQuery(req.GetString("level", ""), req.GetString("since", ""), 0, nil)
		if err != nil {
			return mcp.NewToolResultError(mcpJackErrorText(err)), nil
		}
		tail := min(max(req.GetInt("tail", mcpJackLogTail), 1), mcpJackLogLimit)
		match := containsFold(req.GetString("contains", ""))
		if after, ok := req.GetArguments()["after"].(float64); ok {
			return mcpJackLogAfter(home, int64(after), q, match, tail)
		}
		entries, next, err := opsLogsRead(home, q)
		if err != nil {
			return noLog(err), nil
		}
		if match != nil {
			entries = slices.DeleteFunc(entries, func(e angel.LogEntry) bool { return !match(e.Message) })
		}
		entries = entries[max(len(entries)-tail, 0):]
		result := mcpJackLogResult{Next: next}
		result.Entries, result.More = fitNewest(mcpJackLogEntries(entries))
		return mcpJackResult(result)
	}
}

// mcpJackLogAfter reads forward; the limit shrinks until the answer fits, so next
// never passes an entry the caller did not get.
func mcpJackLogAfter(home string, after int64, q angel.LogQuery, match func(string) bool, limit int) (*mcp.CallToolResult, error) {
	for {
		entries, next, more, err := angel.ReadLogAfter(home, after, q, match, limit)
		if err != nil {
			return noLog(err), nil
		}
		result := mcpJackLogResult{Entries: mcpJackLogEntries(entries), Next: next, More: more}
		if _, cut := fitNewest(result.Entries); !cut || limit == 1 {
			return mcpJackResult(result)
		}
		limit /= 2
	}
}

type mcpJackLogMatch struct {
	mcpJackLogEntry
	Before []mcpJackLogEntry `json:"before,omitempty"`
	After  []mcpJackLogEntry `json:"after,omitempty"`
}

type mcpJackSearchResult struct {
	Matches []mcpJackLogMatch `json:"matches"`
	Total   int               `json:"total"`
	More    bool              `json:"more,omitempty"`
}

func mcpJackLogSearchHandler(home string) server.ToolHandlerFunc {
	return func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		search, err := mcpJackLogSearch(req)
		if err != nil {
			return mcp.NewToolResultError(mcpJackErrorText(err)), nil
		}
		found, err := angel.SearchLog(home, search)
		if err != nil {
			return noLog(err), nil
		}
		matches := make([]mcpJackLogMatch, len(found.Matches))
		for i, m := range found.Matches {
			matches[i] = mcpJackLogMatch{mcpJackLogEntry: newMCPJackLogEntry(m.LogEntry), Before: mcpJackLogEntries(m.Before), After: mcpJackLogEntries(m.After)}
		}
		kept, _ := fitNewest(matches)
		return mcpJackResult(mcpJackSearchResult{Matches: kept, Total: found.Total, More: len(kept) < found.Total})
	}
}

func mcpJackLogSearch(req mcp.CallToolRequest) (angel.LogSearch, error) {
	query := req.GetString("query", "")
	if query == "" {
		return angel.LogSearch{}, errors.New("argument \"query\" is required")
	}
	q, err := opsLogsQuery(req.GetString("level", "debug"), req.GetString("since", ""), 0, nil)
	if err != nil {
		return angel.LogSearch{}, err
	}
	search := angel.LogSearch{
		MinLevel: q.MinLevel,
		Since:    q.Since,
		Limit:    min(max(req.GetInt("limit", mcpJackSearchHits), 1), mcpJackSearchMax),
		Context:  min(max(req.GetInt("context", 0), 0), mcpJackContextMax),
	}
	if until := req.GetString("until", ""); until != "" {
		window, err := parseWindowFor("logs", until)
		if err != nil {
			return angel.LogSearch{}, err
		}
		search.Until = time.Now().Add(-window)
	}
	search.Match, err = mcpJackLogMatcher(query, req.GetBool("regex", false), req.GetBool("case_sensitive", false))
	return search, err
}

// mcpJackLogMatcher matches messages against the query of a search.
func mcpJackLogMatcher(query string, isRegex, sensitive bool) (func(string) bool, error) {
	switch {
	case isRegex:
		if !sensitive {
			query = "(?i)" + query
		}
		re, err := regexp.Compile(query)
		if err != nil {
			return nil, errors.New("argument \"query\" is not a regular expression")
		}
		return re.MatchString, nil
	case sensitive:
		return func(message string) bool { return strings.Contains(message, query) }, nil
	}
	return containsFold(query), nil
}
