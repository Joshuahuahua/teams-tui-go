package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

var osc11Reply = regexp.MustCompile(`rgb:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})`)

// queryTerminalBackground asks the terminal for its background colour with OSC 11 and returns
// "#rrggbb", or "" if there is no answer.
// termenv skips this under tmux, but tmux answers OSC 11 itself, so we do the query directly.
// It must run before Bubble Tea starts reading stdin.
func queryTerminalBackground() string {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return ""
	}
	defer tty.Close()
	fd := tty.Fd()
	state, err := term.MakeRaw(fd)
	if err != nil {
		return ""
	}
	defer term.Restore(fd, state)

	if _, err := tty.WriteString("\x1b]11;?\x1b\\"); err != nil {
		return ""
	}
	var reply []byte
	buf := make([]byte, 128)
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) && len(reply) < 256 {
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, int(time.Until(deadline).Milliseconds())+1)
		if err != nil && err != unix.EINTR {
			return ""
		}
		if n <= 0 {
			continue
		}
		k, err := tty.Read(buf)
		if err != nil {
			return ""
		}
		reply = append(reply, buf[:k]...)
		if m := osc11Reply.FindSubmatch(reply); m != nil &&
			(strings.HasSuffix(string(reply), "\a") || strings.HasSuffix(string(reply), "\x1b\\") ||
				len(m[3]) >= 4 || len(reply) > 0 && reply[len(reply)-1] == '\\') {
			return parseOSC11(reply)
		}
	}
	return parseOSC11(reply)
}

// parseOSC11 converts a reply such as "rgb:0909/0303/0000" to "#rrggbb".
func parseOSC11(reply []byte) string {
	m := osc11Reply.FindSubmatch(reply)
	if m == nil {
		return ""
	}
	out := "#"
	for _, part := range m[1:4] {
		v, err := strconv.ParseUint(string(part), 16, 32)
		if err != nil {
			return ""
		}
		max := uint64(1)<<(4*uint(len(part))) - 1
		out += fmt.Sprintf("%02x", v*255/max)
	}
	return out
}
