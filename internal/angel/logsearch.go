package angel

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// LogSearch looks through the whole angel log, the rotated file included.
type LogSearch struct {
	MinLevel     string
	Since, Until time.Time
	// Match tells whether a message is wanted; nil wants every message.
	Match func(message string) bool
	// Limit keeps the newest matches only; it must be positive.
	Limit int
	// Context is how many entries around a match come with it.
	Context int
}

// LogMatch is one found entry with its neighbours of any level.
type LogMatch struct {
	LogEntry
	Before []LogEntry `json:"before,omitempty"`
	After  []LogEntry `json:"after,omitempty"`
}

// LogFound is what SearchLog found: the newest matches in the order of the
// log, and how many there were in all.
type LogFound struct {
	Matches []LogMatch `json:"matches"`
	Total   int        `json:"total"`
}

// SearchLog reads netivri.log.1 and netivri.log line by line, so the memory it
// takes does not grow with the log. No log at all is os.ErrNotExist.
func SearchLog(home string, s LogSearch) (LogFound, error) {
	found := LogFound{Matches: []LogMatch{}}
	level := LogQuery{MinLevel: s.MinLevel, Since: s.Since}
	var before []LogEntry
	var open []*LogMatch // matches that still wait for the entries after them
	var matches []*LogMatch
	var p logParser
	read := false
	for _, path := range []string{LogPath(home) + ".1", LogPath(home)} {
		err := eachLine(path, 0, func(line string, _ int64, _ bool) bool {
			e, ok := p.entry(line)
			if !ok {
				return true
			}
			waiting := open[:0]
			for _, m := range open {
				m.After = append(m.After, e)
				if len(m.After) < s.Context {
					waiting = append(waiting, m)
				}
			}
			open = waiting
			if level.match(e) && (s.Until.IsZero() || !e.Time.After(s.Until)) && (s.Match == nil || s.Match(e.Message)) {
				found.Total++
				m := &LogMatch{LogEntry: e, Before: append([]LogEntry(nil), before...)}
				if matches = append(matches, m); len(matches) > s.Limit {
					matches = matches[1:]
				}
				if s.Context > 0 {
					open = append(open, m)
				}
			}
			if s.Context > 0 {
				if before = append(before, e); len(before) > s.Context {
					before = before[1:]
				}
			}
			return true
		})
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return LogFound{}, err
		}
		read = true
	}
	if !read {
		return LogFound{}, os.ErrNotExist
	}
	for _, m := range matches {
		found.Matches = append(found.Matches, *m)
	}
	return found, nil
}

// ReadLogAfter returns up to limit entries written after the offset from that
// match q (its Tail is not used) and the offset to continue from. Only complete
// lines count. A log that is shorter than from was rotated and is read from its
// start; more reports that the limit stopped the read.
func ReadLogAfter(home string, from int64, q LogQuery, match func(string) bool, limit int) (entries []LogEntry, next int64, more bool, err error) {
	info, err := os.Stat(LogPath(home))
	if err != nil {
		return nil, 0, false, err
	}
	if from < 0 || from > info.Size() {
		from = 0
	}
	next = from
	var p logParser
	err = eachLine(LogPath(home), from, func(line string, end int64, complete bool) bool {
		if !complete {
			return false
		}
		e, ok := p.entry(line)
		if ok && q.match(e) && (match == nil || match(e.Message)) {
			if len(entries) == limit {
				more = true
				return false
			}
			entries = append(entries, e)
		}
		next = end
		return true
	})
	return entries, next, more, err
}

// eachLine calls f for every line of the file from the offset on, with the
// offset after the line, until f returns false. complete is false for a last
// line without its newline.
func eachLine(path string, from int64, f func(line string, end int64, complete bool) bool) error {
	file, err := os.Open(path) //nolint:gosec // G304: a log below the operator-owned state directory
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReader(file)
	offset := from
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			offset += int64(len(line))
			if !f(strings.TrimSuffix(line, "\n"), offset, strings.HasSuffix(line, "\n")) {
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
