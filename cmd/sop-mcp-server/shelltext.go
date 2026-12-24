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
	// optionPrograms take an option that runs another program, and runsAnother is
	// that option. Git accepts any clear start of a long one.
	optionPrograms = regexp.MustCompile(`^(rg|git\s+(grep|log|show|diff))\b`)
	runsAnother    = regexp.MustCompile(`--pre\b|--hostname-bin|--op|--ext|--textc|-[A-Za-z0-9]*O`)
	// unquote takes out what the shell takes out of a word: quotes, backslashes
	// and variables, which may be empty. What is left of a $ is not followed.
	unquote = regexp.MustCompile(`\\\n|['"\\]|\$([A-Za-z0-9][A-Za-z0-9_]*|[@*#?!]|\{[A-Za-z0-9][A-Za-z0-9_]*\})`)
	unclear = regexp.MustCompile("[$`][A-Za-z0-9_{(-]|`")
	// heredocStart takes the plain spellings: <<EOF, <<'EOF' and <<"EOF".
	heredocStart = regexp.MustCompile(`^<<\s?(['"]?)([A-Za-z_][A-Za-z0-9_]*)(['"]?)(?:[\s;|&)]|$)`)
)

func onlyText(command string) bool {
	parts, ok := shellCommands(command)
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if optionPrograms.MatchString(p) {
			// The option can be split by quotes, so look at the line without them.
			if plain := unquote.ReplaceAllString(command, ""); runsAnother.MatchString(plain) || unclear.MatchString(plain) {
				return false
			}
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
	first := true // nothing of the current command was seen yet
	end := func() {
		first = true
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
			if top() != '`' && first {
				return nil, false // what it prints is the command
			}
			end()
			if top() == '`' {
				pop()
				first = false
			} else {
				stack = append(stack, '`')
			}
		case next(i) == '(' && (c == '$' || top() != '"' && (c == '<' || c == '>')):
			if next(i+1) == '(' {
				return nil, false // arithmetic, where << is not a heredoc
			}
			if first {
				return nil, false // what it prints is the command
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
			first = false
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
			first = false
		case c == '&' && redirect == i-1 && i > 0 && (next(i) == '-' || next(i) >= '0' && next(i) <= '9'): // 2>&1
		case strings.IndexByte(";|&(){}", c) >= 0:
			end()
		default:
			if c == '>' {
				redirect = i
			}
			first = first && (c == ' ' || c == '\t')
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

var (
	// mentions is a command that looks a program up, installs it or handles its
	// name as text. The program named after it does not run.
	mentions = regexp.MustCompile(`^\s*(sudo\s+(-u\s+\S+\s+|-\S+\s+)*)?(\S*/)?(which|whereis|whatis|type|hash|command\s+-[vV]|man|tldr|info|` +
		`brew|port|apt|apt-get|aptitude|yum|dnf|apk|pacman|zypper|snap|pip3?|npm|choco|winget|scoop|` +
		`echo|printf|grep|egrep|rg|cat|head|tail|less|more|sed|awk|ls|file|stat|touch|chmod|chown|cp|mv|mkdir|rm|vim?|nano|code|` +
		`git\s+(add|commit|log|grep|tag|rm|mv))\s`)
	// asksHelp is what follows a program that only prints about itself.
	asksHelp = regexp.MustCompile(`\s(--version|--help|-V|-\?)(\s|$)|\shelp\s*$`)
)

// onlyMentioned reports that the program at command[from:to] is named on the
// line but does not do its work: it is in a comment, another command looks it up
// or prints its name, or it is asked for its version or help.
func onlyMentioned(command string, from, to int) bool {
	start, inner := 0, 0 // of this command, and of the quoted text it is in
	var quote byte
	for i := 0; i < from; i++ {
		c := command[i]
		switch {
		case c == '\\' && quote != '\'':
			i++
		case quote == 0 && c == '#' && (i == 0 || strings.IndexByte(" \t\n;|&(", command[i-1]) >= 0):
			end := strings.IndexByte(command[i:], '\n')
			if end < 0 || i+end >= from {
				return true
			}
			i += end
			start, inner = i+1, i+1
		case strings.IndexByte("\n;|&(`", c) >= 0:
			start, inner = i+1, i+1
		case c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote, inner = c, i+1
		}
	}
	if mentions.MatchString(command[start:from]) || mentions.MatchString(command[inner:from]) {
		return true
	}
	rest := command[to:]
	if end := strings.IndexAny(rest, "\n;|&)`'\""); end >= 0 {
		rest = rest[:end]
	}
	return asksHelp.MatchString(rest)
}
