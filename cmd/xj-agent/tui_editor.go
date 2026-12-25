package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"golang.org/x/term"
)

var errTUIInterrupt = errors.New("interrupted")

type tuiLineState struct {
	buf []rune
	pos int
}

func (s *tuiLineState) String() string { return string(s.buf) }

func (s *tuiLineState) set(text string) {
	s.buf = []rune(text)
	s.pos = len(s.buf)
}

func (s *tuiLineState) insert(text string) {
	for _, r := range text {
		if r == '\r' || r == '\n' || !unicode.IsPrint(r) {
			continue
		}
		s.buf = append(s.buf, 0)
		copy(s.buf[s.pos+1:], s.buf[s.pos:])
		s.buf[s.pos] = r
		s.pos++
	}
}

func (s *tuiLineState) backspace() bool {
	if s.pos <= 0 {
		return false
	}
	s.buf = append(s.buf[:s.pos-1], s.buf[s.pos:]...)
	s.pos--
	return true
}

func (s *tuiLineState) deleteAt() bool {
	if s.pos >= len(s.buf) {
		return false
	}
	s.buf = append(s.buf[:s.pos], s.buf[s.pos+1:]...)
	return true
}

func (s *tuiLineState) move(delta int) {
	s.pos += delta
	if s.pos < 0 {
		s.pos = 0
	}
	if s.pos > len(s.buf) {
		s.pos = len(s.buf)
	}
}

func (s *tuiLineState) killBefore() {
	if s.pos <= 0 {
		return
	}
	s.buf = append([]rune(nil), s.buf[s.pos:]...)
	s.pos = 0
}

func (s *tuiLineState) killAfter() {
	if s.pos >= len(s.buf) {
		return
	}
	s.buf = append([]rune(nil), s.buf[:s.pos]...)
}

func (s *tuiLineState) killWordBefore() {
	i := s.pos
	for i > 0 && unicode.IsSpace(s.buf[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(s.buf[i-1]) {
		i--
	}
	s.buf = append(s.buf[:i], s.buf[s.pos:]...)
	s.pos = i
}

// tuiRuneWidth 粗略计算终端显示宽度，覆盖常见东亚宽字符，足够用于行内光标定位。
func tuiRuneWidth(r rune) int {
	if r == 0 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200d {
		return 0
	}
	switch {
	case r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)):
		return 2
	}
	return 1
}

func tuiDisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += tuiRuneWidth(r)
	}
	return w
}

func tuiRedrawLine(prompt string, st *tuiLineState) {
	var b strings.Builder
	b.WriteString("\r\x1b[2K")
	b.WriteString(prompt)
	b.WriteString(st.String())
	if tail := tuiDisplayWidth(string(st.buf[st.pos:])); tail > 0 {
		fmt.Fprintf(&b, "\x1b[%dD", tail)
	}
	_, _ = os.Stdout.WriteString(b.String())
}

func tuiLongestCommonPrefix(items []string) string {
	if len(items) == 0 {
		return ""
	}
	prefix := []rune(items[0])
	for _, item := range items[1:] {
		r := []rune(item)
		n := len(prefix)
		if len(r) < n {
			n = len(r)
		}
		i := 0
		for i < n && prefix[i] == r[i] {
			i++
		}
		prefix = prefix[:i]
	}
	return string(prefix)
}

// tuiReadLine 在 raw mode 下提供行编辑、历史浏览与 Tab 补全；返回时恢复终端状态。
func tuiReadLine(prompt string, complete func(string) []string, history []string) (string, error) {
	fd := int(os.Stdin.Fd())
	prev, err := term.MakeRaw(fd)
	if err != nil {
		return "", fmt.Errorf("无法切换终端为交互模式：%w", err)
	}
	defer func() { _ = term.Restore(fd, prev) }()

	var st tuiLineState
	histIdx := len(history)
	var draft string
	reader := bufio.NewReader(os.Stdin)
	_, _ = os.Stdout.WriteString(prompt)

	historyPrev := func() {
		if len(history) == 0 || histIdx <= 0 {
			return
		}
		if histIdx == len(history) {
			draft = st.String()
		}
		histIdx--
		st.set(history[histIdx])
	}
	historyNext := func() {
		if histIdx >= len(history) {
			return
		}
		histIdx++
		if histIdx == len(history) {
			st.set(draft)
		} else {
			st.set(history[histIdx])
		}
	}
	readEscape := func() string {
		next, _, err := reader.ReadRune()
		if err != nil {
			return ""
		}
		if next != '[' && next != 'O' {
			return string(next)
		}
		var seq strings.Builder
		for i := 0; i < 16; i++ {
			r, _, err := reader.ReadRune()
			if err != nil {
				break
			}
			seq.WriteRune(r)
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '~' {
				break
			}
		}
		return string(next) + seq.String()
	}

	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				_, _ = os.Stdout.WriteString("\r\n")
				return "", io.EOF
			}
			return "", err
		}
		switch r {
		case '\r', '\n':
			_, _ = os.Stdout.WriteString("\r\n")
			return st.String(), nil
		case 3: // Ctrl-C
			_, _ = os.Stdout.WriteString("^C\r\n")
			return "", errTUIInterrupt
		case 4: // Ctrl-D
			if len(st.buf) == 0 {
				_, _ = os.Stdout.WriteString("\r\n")
				return "", io.EOF
			}
			st.deleteAt()
		case 1: // Ctrl-A
			st.pos = 0
		case 5: // Ctrl-E
			st.pos = len(st.buf)
		case 11: // Ctrl-K
			st.killAfter()
		case 21: // Ctrl-U
			st.killBefore()
		case 23: // Ctrl-W
			st.killWordBefore()
		case 12: // Ctrl-L
			_, _ = os.Stdout.WriteString("\x1b[H\x1b[2J")
			_, _ = os.Stdout.WriteString(prompt + st.String())
			continue
		case 8, 127: // Backspace
			st.backspace()
		case 9: // Tab
			if complete != nil {
				cands := complete(st.String())
				if len(cands) == 1 {
					st.set(cands[0])
				} else if len(cands) > 1 {
					prefix := tuiLongestCommonPrefix(cands)
					if len([]rune(prefix)) > len(st.buf) {
						st.set(prefix)
					}
					_, _ = os.Stdout.WriteString("\r\n" + strings.Join(cands, "  ") + "\r\n")
					tuiRedrawLine(prompt, &st)
					continue
				}
			}
		case 27: // ESC 序列
			seq := readEscape()
			switch seq {
			case "[A", "OA":
				historyPrev()
			case "[B", "OB":
				historyNext()
			case "[C", "OC":
				st.move(1)
			case "[D", "OD":
				st.move(-1)
			case "[H", "OH", "[1~", "[7~":
				st.pos = 0
			case "[F", "OF", "[4~", "[8~":
				st.pos = len(st.buf)
			case "[3~":
				st.deleteAt()
			}
		default:
			if unicode.IsPrint(r) {
				st.insert(string(r))
			}
		}
		tuiRedrawLine(prompt, &st)
	}
}
