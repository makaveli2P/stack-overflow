package tui

import (
	"strings"
	"testing"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// Options.ShotLink: a viewer who joined over another address (Tailscale,
// for example) sees each shared link with that address, in the chat panel
// and in the notice. The chat line itself keeps the link of the player who
// took the shot.
func TestSharedShotLinkForViewer(t *testing.T) {
	const viewerURL = "http://100.64.0.7:2280/zyxwvutsrq"
	h := hlHarness(t, testRenderer())
	var got []string
	h.m.shot.link = func(raw string) string {
		got = append(got, raw)
		return strings.Replace(raw, "192.168.1.20", "100.64.0.7", 1)
	}
	line := server.ChatLine{At: h.now, Name: "Priya", Text: "shared a screenshot", Shot: testOtherURL}
	h.say(line)
	want := "Priya shared a screenshot: " + viewerURL + " · Cmd+click to open"
	if h.m.notice.text != want || h.m.notice.url != viewerURL {
		t.Fatalf("notice = %q (url %q), want %q", h.m.notice.text, h.m.notice.url, want)
	}
	lines := h.m.chatLines(40)
	if last := plainChat(lines[len(lines)-1]); last != viewerURL {
		t.Errorf("chat link line = %q, want %q", last, viewerURL)
	}
	if v := stripANSI(h.viewAt(172, 51)); strings.Contains(v, testOtherURL) || !strings.Contains(v, viewerURL) {
		t.Errorf("the view shows the wrong link:\n%s", v)
	}
	if h.m.snap.Chat[len(h.m.snap.Chat)-1] != line {
		t.Errorf("the chat line changed: %+v", h.m.snap.Chat[len(h.m.snap.Chat)-1])
	}
	for _, raw := range got {
		if raw != testOtherURL {
			t.Errorf("ShotLink got %q, want the stored link", raw)
		}
	}
	// A viewer link that is too wide for the panel gives the dim line,
	// never a cut link.
	h.m.shot.link = func(string) string { return "http://[fd7a:115c:a1e0::1234:5678]:2280/zyxwvutsrq" }
	lines = h.m.chatLines(40)
	if got := plainChat(lines[len(lines)-1]); got != shotLinkTooLong {
		t.Errorf("too-wide viewer link line = %q", got)
	}
}

// Without the hook, the link shows as it is.
func TestSharedShotLinkNoHook(t *testing.T) {
	h := hlHarness(t, testRenderer())
	h.m.shot.link = nil
	if got := h.m.shotLink(testOtherURL); got != testOtherURL {
		t.Errorf("shotLink = %q", got)
	}
}

// plainChat is a chat panel line without styles, the highlight marker and
// the padding.
func plainChat(l string) string {
	return strings.TrimSpace(strings.TrimPrefix(stripANSI(l), chatMarker))
}
