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
	runsAnother  = regexp.MustCompile(`\s(--pre\b|-O|--open-files-in-pager|--ext-diff|--textconv)`)
	heredocStart = regexp.MustCompile(`<<-?\s*(['"\\]?)([A-Za-z_][A-Za-z0-9_]*)['"]?`)
)

func onlyText(command string) bool {
	command, closed := dropHeredocs(command)
	parts, ok := shellCommands(command)
	if !closed || !ok || len(parts) == 0 {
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

// dropHeredocs removes the bodies of heredocs whose text the shell does not
// expand. closed is false when one has no end marker.
func dropHeredocs(s string) (rest string, closed bool) {
	lines := strings.Split(s, "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		m := heredocStart.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		end := i + 1
		for end < len(lines) && strings.TrimLeft(lines[end], "\t") != m[2] {
			end++
		}
		if end == len(lines) {
			return s, false
		}
		body := strings.Join(lines[i+1:end], "\n")
		if m[1] == "" && strings.ContainsAny(body, "$`") {
			out = append(out, "unquoted-heredoc") // it can hold $(command), so read it as an unknown program
		}
		i = end
	}
	return strings.Join(out, "\n"), true
}

// shellCommands splits a command line into the simple commands in it, including
// the ones inside $( ), backticks and <( ). Quoted text stays out of the way. ok
// is false when quotes or brackets do not close.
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
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case top() == '\'':
			if c == '\'' {
				pop()
			}
		case c == '\\':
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
		case i+1 < len(s) && s[i+1] == '(' && (c == '$' || top() != '"' && (c == '<' || c == '>')):
			end()
			stack = append(stack, '(')
			i++
		case top() == '"':
			if c == '"' {
				pop()
			}
		case c == '\'' || c == '"':
			stack = append(stack, c)
			cur.WriteByte('_') // keeps a quoted word a word
		case c == ')' && top() == '(':
			end()
			pop()
		case c == '&' && (i > 0 && s[i-1] == '>' || i+1 < len(s) && s[i+1] == '>'): // 2>&1 and &>file
		case strings.IndexByte(";|&\n(){}", c) >= 0:
			end()
		default:
			cur.WriteByte(c)
		}
	}
	end()
	return parts, len(stack) == 0
}
