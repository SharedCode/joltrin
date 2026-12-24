package main

import (
	"regexp"
	"strings"
)

var (
	// mentions is a command that looks a program up, installs it or handles its
	// name as text. The program named after it does not run.
	mentions = regexp.MustCompile(`^\s*((\S*/)?(sudo|env|nohup|nice|time|exec|builtin|xargs)\s+(-u\s+\S+\s+|-\S+\s+|\w+=\S*\s+)*|\w+=\S*\s+)*(\S*/)?(which|whereis|whatis|type|hash|command\s+-[vV]|man|tldr|info|` +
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
