package angel

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func logText(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func messages(entries []LogEntry) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Message
	}
	return strings.Join(out, "|")
}

func has(text string) func(string) bool {
	return func(m string) bool { return strings.Contains(m, text) }
}

func TestSearchLogReadsTheRotatedFileAndGivesContext(t *testing.T) {
	home := t.TempDir()
	writeLog(t, home, logText(
		"2026-12-02T10:00:00Z INFO node c down",
		"2026-12-02T11:00:00Z INFO after",
	))
	if err := os.WriteFile(LogPath(home)+".1", []byte(logText(
		"2026-12-01T10:00:00Z INFO before a",
		"2026-12-01T10:00:01Z WARN node a down",
		"2026-12-01T10:00:02Z DEBUG node b down",
	)), 0o600); err != nil {
		t.Fatal(err)
	}

	found, err := SearchLog(home, LogSearch{Match: has("down"), Limit: 10, Context: 1})
	if err != nil {
		t.Fatal(err)
	}
	if found.Total != 3 || len(found.Matches) != 3 {
		t.Fatalf("found = %+v", found)
	}
	first, last := found.Matches[0], found.Matches[2]
	if first.Message != "node a down" || messages(first.Before) != "before a" || messages(first.After) != "node b down" {
		t.Errorf("first match = %+v", first)
	}
	if last.Message != "node c down" || messages(last.Before) != "node b down" || messages(last.After) != "after" {
		t.Errorf("last match = %+v", last)
	}

	// The newest matches are kept; the total counts all of them.
	found, err = SearchLog(home, LogSearch{Match: has("down"), Limit: 1})
	if err != nil || found.Total != 3 || len(found.Matches) != 1 || found.Matches[0].Message != "node c down" {
		t.Fatalf("limit 1: %+v %v", found, err)
	}

	found, err = SearchLog(home, LogSearch{
		MinLevel: LevelInfo,
		Since:    time.Date(2026, 12, 1, 10, 0, 1, 0, time.UTC),
		Until:    time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC),
		Limit:    10,
	})
	if err != nil || found.Total != 1 || found.Matches[0].Message != "node a down" {
		t.Fatalf("level and window: %+v %v", found, err)
	}
}

func TestSearchLogWithoutALog(t *testing.T) {
	if _, err := SearchLog(t.TempDir(), LogSearch{Limit: 1}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadLogAfterFollowsWithoutSkipping(t *testing.T) {
	home := t.TempDir()
	writeLog(t, home, logText(
		"2026-12-01T10:00:00Z INFO one",
		"2026-12-01T10:00:01Z INFO two",
		"2026-12-01T10:00:02Z INFO three",
	))
	entries, next, more, err := ReadLogAfter(home, 0, LogQuery{}, nil, 2)
	if err != nil || !more || messages(entries) != "one|two" {
		t.Fatalf("first page: %q more=%v err=%v", messages(entries), more, err)
	}
	entries, next, more, err = ReadLogAfter(home, next, LogQuery{}, nil, 2)
	if err != nil || more || messages(entries) != "three" {
		t.Fatalf("second page: %q more=%v err=%v", messages(entries), more, err)
	}
	// A line that is still being written waits for its end.
	appendLog(t, home, "2026-12-01T10:00:03Z INFO fo")
	entries, same, _, err := ReadLogAfter(home, next, LogQuery{}, nil, 2)
	if err != nil || len(entries) != 0 || same != next {
		t.Fatalf("partial line: %q next=%d want %d err=%v", messages(entries), same, next, err)
	}
	appendLog(t, home, "ur\n")
	entries, next, _, err = ReadLogAfter(home, next, LogQuery{}, has("fo"), 2)
	if err != nil || messages(entries) != "four" {
		t.Fatalf("finished line: %q err=%v", messages(entries), err)
	}
	// A rotated log is read from its start.
	writeLog(t, home, logText("2026-12-01T11:00:00Z INFO new"))
	entries, _, _, err = ReadLogAfter(home, next, LogQuery{}, nil, 2)
	if err != nil || messages(entries) != "new" {
		t.Fatalf("after rotation: %q err=%v", messages(entries), err)
	}
}

func TestReadLogAfterEdges(t *testing.T) {
	if _, _, _, err := ReadLogAfter(t.TempDir(), 0, LogQuery{}, nil, 1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no log: %v", err)
	}
	home := t.TempDir()
	writeLog(t, home, logText("2026-12-01T10:00:00Z DEBUG quiet", "not an entry", "2026-12-01T10:00:01Z ERROR loud"))
	// A negative position reads from the start; a line that is no entry goes
	// with the entry before it.
	entries, next, more, err := ReadLogAfter(home, -5, LogQuery{}, nil, 10)
	if err != nil || more || messages(entries) != "quiet|not an entry|loud" || entries[1].Level != LevelDebug {
		t.Fatalf("%q %v %v", messages(entries), more, err)
	}
	// Past the end of the file is a rotated log.
	entries, again, _, err := ReadLogAfter(home, next+100, LogQuery{MinLevel: LevelError}, nil, 10)
	if err != nil || messages(entries) != "loud" || again != next {
		t.Fatalf("%q next=%d want %d err=%v", messages(entries), again, next, err)
	}
}

func TestSearchLogReportsALogItCannotRead(t *testing.T) {
	home := t.TempDir()
	// A directory where the log has to be.
	if err := os.MkdirAll(LogPath(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := SearchLog(home, LogSearch{Limit: 1}); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	if _, _, _, err := ReadLogAfter(home, 0, LogQuery{}, nil, 1); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("follow: %v", err)
	}
}
