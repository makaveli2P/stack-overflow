package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// Batch-17 tests: the -sb, -bb and -stack flags and the table settings
// that the host changes in the game. A change lasts until the server
// stops: each start uses the flags or their defaults.

// changeSettings runs a room on path with the default flags, and the host
// sets ts in the game.
func changeSettings(t *testing.T, path string, ts server.TableSettings) {
	t.Helper()
	o, err := parseServerFlags(nil, env(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	room, err := server.NewRoom(o.roomConfig(path))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		room.Run(ctx)
		close(done)
	}()
	s, err := room.ConnectWith("key:host", "host", server.ConnectOptions{Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetTableSettings(ts); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	if err := room.SaveErr(); err != nil {
		t.Fatal(err)
	}
}

// startWith parses args, starts a room on path the way run does, and
// returns the room config and the banner.
func startWith(t *testing.T, path string, args ...string) (server.Config, string) {
	t.Helper()
	o, err := parseServerFlags(append([]string{"-host", "127.0.0.1"}, args...), env(nil), io.Discard)
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	room, err := server.NewRoom(o.roomConfig(path))
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	var banner bytes.Buffer
	printWelcome(&banner, o, path, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	room.Run(ctx) // releases the state lock
	return room.Config(), banner.String()
}

// A change with the U key does not go to the state file. The next start
// uses the defaults (blinds 5/10, a buy-in of 1,000 chips = ₹200), or the
// flags that the host passes.
func TestRestartUsesTheFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	const defaults = "blinds 5/10 · buy-in 1000 chips (₹200)"

	rc, banner := startWith(t, path)
	if rc.SmallBlind != 5 || rc.BigBlind != 10 || rc.StartingStack != 1000 {
		t.Errorf("defaults: %d/%d buy-in %d", rc.SmallBlind, rc.BigBlind, rc.StartingStack)
	}
	if !strings.Contains(banner, defaults) {
		t.Errorf("default banner:\n%s", banner)
	}

	changeSettings(t, path, server.TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 2000})
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "small_blind") {
		t.Errorf("the state file keeps the change (err %v):\n%s", err, data)
	}

	rc, banner = startWith(t, path)
	if rc.SmallBlind != 5 || rc.BigBlind != 10 || rc.StartingStack != 1000 {
		t.Errorf("restart after a change: %d/%d buy-in %d, want the defaults 5/10 buy-in 1000",
			rc.SmallBlind, rc.BigBlind, rc.StartingStack)
	}
	if !strings.Contains(banner, defaults) || strings.Contains(banner, "state file:") {
		t.Errorf("banner after a restart:\n%s", banner)
	}

	rc, banner = startWith(t, path, "-sb", "25", "-bb", "50", "-stack", "2000")
	if rc.SmallBlind != 25 || rc.BigBlind != 50 || rc.StartingStack != 2000 {
		t.Errorf("-sb 25 -bb 50 -stack 2000: %d/%d buy-in %d", rc.SmallBlind, rc.BigBlind, rc.StartingStack)
	}
	if !strings.Contains(banner, "blinds 25/50 · buy-in 2000 chips (₹400)") {
		t.Errorf("banner with flags:\n%s", banner)
	}
}

// At the parse, the -sb, -bb, -stack and -chips-per-unit values (with the
// default of each flag that the host did not pass) must pass the rules of
// server.CheckTableSettings. The message starts with the flag, and the
// hint names "stack-overflow -h".
func TestFlagSettingsUseTheTableRules(t *testing.T) {
	const hint = "Type \"stack-overflow -h\" to see the flags.\n"
	for _, c := range []struct {
		args []string
		msg  string // the start of the message, or the full message with "\n"
	}{
		{[]string{"-bb", "200"}, "-stack: the buy-in must be 10 big blinds or more: use 2,000 chips or more (got -sb 5 -bb 200 -stack 1000 -chips-per-unit 5)\n"},
		{[]string{"-chips-per-unit", "3"}, "-stack: the buy-in must give a whole amount of money: use a multiple of 3 chips (got -sb 5 -bb 10 -stack 1000 -chips-per-unit 3)\n"},
		{[]string{"-sb", "20"}, "-bb: the big blind must be the same as the small blind or more"},
		{[]string{"-stack", "1002"}, "-stack: the buy-in must give a whole amount of money: use a multiple of 5 chips"},
		{[]string{"-sb", "10", "-stack", "50"}, "-stack: the buy-in must be 10 big blinds or more: use 100 chips or more"},
		{[]string{"-bb", "2000000"}, "-bb: the big blind must be 1,000,000 or less"},
		{[]string{"-bb", "0"}, "-bb: the big blind must be the same as the small blind or more"},
		{[]string{"-stack", "10000005"}, "-stack: the buy-in must be 10,000,000 chips or less"},
		{[]string{"-stack", "0"}, "-stack: the buy-in must be 10 big blinds or more"},
		{[]string{"-sb", "0"}, "-sb: the small blind must be 1 or more"},
		{[]string{"-sb", "10", "-bb", "5"}, "-bb: the big blind must be the same as the small blind or more"},
	} {
		var errb bytes.Buffer
		_, err := parseServerFlags(c.args, env(nil), &errb)
		if err == nil {
			t.Errorf("%q: no error", c.args)
			continue
		}
		msg := errb.String()
		if !strings.HasPrefix(msg, c.msg) || !strings.HasSuffix(msg, hint) {
			t.Errorf("%q: message %q, want the start %q and the hint", c.args, msg, c.msg)
		}
	}
	for _, args := range [][]string{
		{"-sb", "10", "-bb", "20", "-stack", "200"},
		{"-sb", "100", "-bb", "200", "-stack", "2000"},
		{"-chips-per-unit", "4"},
		{"-chips-per-unit", "3", "-stack", "999"},
	} {
		if _, err := parseServerFlags(args, env(nil), io.Discard); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
}

// A bad mix of the table settings flags stops the server at the parse,
// with exit code exitUsage, before it makes a file.
func TestFlagSettingsStopBeforeFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	for _, args := range [][]string{{"-bb", "200"}, {"-chips-per-unit", "3"}} {
		args = append(args, "-state", state, "-port", "48123", "-shot-port", "0")
		if code := realMain(args); code != exitUsage {
			t.Errorf("%q: exit %d, want %d", args, code, exitUsage)
		}
	}
	for _, d := range []string{home, dir} {
		if entries, _ := os.ReadDir(d); len(entries) != 0 {
			t.Errorf("a bad flag made files in %s: %v", d, entries)
		}
	}
}

// The open period can keep a money rate of the state file that the buy-in
// is not a multiple of. The start then shows a note, and does not stop.
func TestBuyInRateNote(t *testing.T) {
	if got := buyInRateNote(1000, 5, "₹"); got != "" {
		t.Errorf("1,000 chips at rate 5: note %q, want none", got)
	}
	if got := buyInRateNote(1000, 0, "₹"); got != "" {
		t.Errorf("rate 0 means 1: note %q, want none", got)
	}
	got := buyInRateNote(1000, 3, "₹")
	for _, part := range []string{"buy-in of 1000 chips is not a multiple of 3 chips", "costs ₹333.33", "push U in the game"} {
		if !strings.Contains(got, part) {
			t.Errorf("note %q does not contain %q", got, part)
		}
	}
}
