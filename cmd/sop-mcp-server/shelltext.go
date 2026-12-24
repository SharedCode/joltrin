package main

import (
	"path"
	"regexp"
	"strings"
)

// A rule matches text, and text is not always a command: searching for "drop
// database" or writing it in a commit message drops nothing. onlyText reports
// that a command line can do no more than print, search or record text, so the
// rules leave it alone. It errs the other way: one program it does not know, in
// any part of the line, and the rules apply to all of it.

var textPrograms = map[string]bool{
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "echo": true, "printf": true, "cat": true, "head": true, "tail": true,
	"wc": true, "cut": true, "tr": true, "uniq": true, "cd": true, "ls": true, "pwd": true, "true": true,
}

var textSubcommands = map[string]*regexp.Regexp{
	"git": regexp.MustCompile(`^(add|commit|log|grep|show|diff|status)$`),
	"gh":  regexp.MustCompile(`^(pr|issue|release|search)$`),
}

var (
	shellAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	// runsAnother is an option that makes rg or git run a program.
	runsAnother = regexp.MustCompile(`\s(--pre\b|-O|--open-files-in-pager|--ext-diff|--textconv)`)
	// heredocStart takes the plain spellings: <<EOF, <<'EOF' and <<"EOF".
	heredocStart = regexp.MustCompile(`^<<\s?(['"]?)([A-Za-z_][A-Za-z0-9_]*)(['"]?)(?:[\s;|&)]|$)`)
)

func onlyText(command string) bool {
	parts, ok := shellCommands(command)
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if runsAnother.MatchString(p) {
			return false
		}
		words := strings.Fields(p)
		for len(words) > 0 && shellAssignment.MatchString(words[0]) {
			// A variable can change what a program runs: GIT_EDITOR, PATH.
			return false
		}
		if len(words) == 0 {
			continue
		}
		if textPrograms[words[0]] {
			continue
		}
		sub := textSubcommands[path.Base(words[0])]
		if sub == nil || words[0] != path.Base(words[0]) || len(words) < 2 || !sub.MatchString(words[1]) {
			return false
		}
	}
	return true
}

// shellCommands splits a command line into the simple commands in it, including
// the ones inside $( ), backticks and <( ). Quoted text stays out of the way. ok
// is false when something does not close, and for syntax where shells differ or
// that this does not follow, so a wrong guess is never taken for text.
func shellCommands(s string) (parts []string, ok bool) {
	var cur strings.Builder
	end := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			parts = append(parts, t)
		}
		cur.Reset()
	}
	// stack holds what is open: ' and " for quotes, ( for $( ) and ` for backticks.
	var stack []byte
	top := func() byte {
		if len(stack) == 0 {
			return 0
		}
		return stack[len(stack)-1]
	}
	pop := func() { stack = stack[:len(stack)-1] }
	next := func(i int) byte {
		if i+1 < len(s) {
			return s[i+1]
		}
		return 0
	}
	var heredocs []string // end markers, waiting for the end of the line
	redirect := -1        // where the last unquoted > was
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case top() == '\'':
			if c == '\'' {
				pop()
			}
		case c == '\\':
			if top() == '`' {
				return nil, false // \` opens another level
			}
			i++
			if top() != '"' && i < len(s) && s[i] != '\n' {
				cur.WriteString("\\") // an escaped name is not a name this knows
			}
		case c == '`':
			end()
			if top() == '`' {
				pop()
			} else {
				stack = append(stack, '`')
			}
		case next(i) == '(' && (c == '$' || top() != '"' && (c == '<' || c == '>')):
			if next(i+1) == '(' {
				return nil, false // arithmetic, where << is not a heredoc
			}
			end()
			stack = append(stack, '(')
			i++
		case top() == '"':
			if c == '"' {
				pop()
			}
		case c == '$' && (next(i) == '\'' || next(i) == '"'):
			return nil, false // $'\'' has its own rules for quotes
		case c == '#' && (i == 0 || strings.IndexByte(" \t\n;|&()", s[i-1]) >= 0):
			return nil, false // a comment can hold an odd quote
		case c == '\'' || c == '"':
			stack = append(stack, c)
			cur.WriteByte('_') // keeps a quoted word a word
		case c == '<' && next(i) == '<':
			m := heredocStart.FindStringSubmatch(s[i:])
			if m == nil {
				return nil, false
			}
			heredocs = append(heredocs, m[1]+m[2]+m[3])
			i += strings.Index(m[0], m[2]) + len(m[2]) + len(m[3]) - 1
		case c == '\n':
			end()
			for _, marker := range heredocs {
				n, ok := heredocBody(s[i+1:], marker)
				if !ok {
					return nil, false
				}
				i += n
			}
			heredocs = nil
		case c == ')' && top() == '(':
			end()
			pop()
		case c == '&' && redirect == i-1 && i > 0 && (next(i) == '-' || next(i) >= '0' && next(i) <= '9'): // 2>&1
		case strings.IndexByte(";|&(){}", c) >= 0:
			end()
		default:
			if c == '>' {
				redirect = i
			}
			cur.WriteByte(c)
		}
	}
	end()
	return parts, len(stack) == 0 && len(heredocs) == 0
}

// heredocBody returns the length of a heredoc body with its end line. marker is
// as written, so a quoted one is known to be plain text. An unquoted one is
// expanded by the shell, and is only accepted with nothing in it to expand.
func heredocBody(s, marker string) (n int, ok bool) {
	word := strings.Trim(marker, `'"`)
	for n < len(s) {
		line, _, more := strings.Cut(s[n:], "\n")
		if line == word {
			return n + len(line), true
		}
		if word == marker && strings.ContainsAny(line, "$`\\") {
			return 0, false
		}
		n += len(line)
		if !more {
			break
		}
		n++
	}
	return 0, false
}
