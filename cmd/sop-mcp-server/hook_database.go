package main

import (
	"path"
	"regexp"
	"strings"
)

// A backup of one database does not make it safe to drop another. databaseOf
// reads the name out of a backup or a drop command, so the two can be compared.
// It returns "" when it is not sure: a variable, an option it does not know, all
// databases. A name it is not sure of is never held against anyone.

var (
	databaseName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	databaseURL  = regexp.MustCompile(`^[a-z0-9+]+://[^?\s]*/([^/?\s]+)(\?\S*)?$`)
	dropSQL      = regexp.MustCompile("(?i)^drop\\s+database\\s+(?:if\\s+exists\\s+)?[\\\\\"'`]*([a-z0-9_][a-z0-9_-]*)(?:[^a-z0-9_.${`-]|[`.]?$|`[^a-z0-9_$])")
	dropAdmin    = regexp.MustCompile(`^mysqladmin\s[^\n;|&]*\sdrop\s+['"]?([A-Za-z0-9_][A-Za-z0-9_-]*)(?:[^A-Za-z0-9_.${-]|$)`)
)

// databaseTool lists the options of one program. Short ones are letters. An
// option that is in none of the lists makes the answer "not sure".
type databaseTool struct {
	flags, values       string // short options without and with a value
	longFlags, longVals string // the same for long ones, with a space around each
	name                string // options that name the database
	part                string // options that leave some of the database out
	tables              bool   // words after the first name tables
}

var databaseTools = map[string]databaseTool{
	"pg_dump": {
		flags: "abBcCOsvwWx", values: "dEfFhjLnNpStTUZ",
		longFlags: " blobs clean create data-only if-exists inserts column-inserts no-acl no-owner no-password no-privileges no-comments no-sync password quote-all-identifiers schema-only serializable-deferrable verbose ",
		longVals:  " dbname compress encoding exclude-schema exclude-table exclude-table-data file format host jobs lock-wait-timeout port role schema superuser table username ",
		name:      " d dbname ", part: " a data-only s schema-only n schema t table ",
	},
	"dropdb": {
		flags: "efiwW", values: "hpU",
		longFlags: " echo force if-exists interactive no-password password ", longVals: " host maintenance-db port username ",
	},
	"mysqldump": {
		flags: "BceCdEfiKlnpqQRtvxY", values: "hPrSu",
		longFlags: " add-drop-database add-drop-table column-statistics compress create-options databases events extended-insert force hex-blob lock-tables no-create-info no-data no-tablespaces opt password quick routines single-transaction skip-lock-tables triggers verbose ",
		longVals:  " host port result-file socket user ",
		part:      " d no-data t no-create-info ", tables: true,
	},
	"mongodump": {
		flags: "v", values: "cdhopu",
		longFlags: " archive gzip oplog quiet ssl verbose ", longVals: " authenticationDatabase collection db host out password port uri username ",
		name: " d db uri ", part: " c collection ",
	},
}

// databaseOf takes the text from where a rule matched.
func databaseOf(command string) string {
	for _, re := range []*regexp.Regexp{dropSQL, dropAdmin} {
		if m := re.FindStringSubmatch(command); m != nil && databaseName.MatchString(m[1]) {
			return m[1]
		}
	}
	words := plainWords(command)
	if len(words) == 0 {
		return ""
	}
	tool, ok := databaseTools[words[0]]
	if !ok {
		return ""
	}
	var names []string
	part, several := false, words[0] == "mysqldump" && regexp.MustCompile(`\s(-\w*B|--databases)\b`).MatchString(command)
	has := func(list, option string) bool { return strings.Contains(list, " "+option+" ") }
	for i := 1; i < len(words); i++ {
		w := words[i]
		var option, value string
		var takes, given bool
		switch {
		case w == "" || w == unsure || w == "-" || w == "--":
			return ""
		case strings.HasPrefix(w, "--"):
			option, value, given = strings.Cut(w[2:], "=")
			takes = has(tool.longVals, option)
			if !takes && !has(tool.longFlags, option) {
				return ""
			}
		case w[0] == '-':
			for j := 1; j < len(w) && !takes; j++ {
				option = w[j : j+1]
				if takes = strings.Contains(tool.values, option); takes {
					value, given = w[j+1:], j+1 < len(w)
				} else if !strings.Contains(tool.flags, option) {
					return ""
				}
				part = part || has(tool.part, option)
				if option == "p" { // mysqldump -psecret
					break
				}
			}
		default:
			names = append(names, w)
			continue
		}
		part = part || has(tool.part, option)
		if takes && !given {
			if i++; i == len(words) || words[i] == unsure && has(tool.name, option) {
				return ""
			}
			value = words[i]
		}
		if takes && has(tool.name, option) {
			names = append(names, value)
		}
	}
	if len(names) > 1 && tool.tables && !several {
		names, part = names[:1], true
	}
	if len(names) != 1 {
		return ""
	}
	name := names[0]
	if m := databaseURL.FindStringSubmatch(name); m != nil {
		name = m[1]
	}
	if !databaseName.MatchString(name) {
		return ""
	}
	if part {
		return "part of " + name
	}
	return name
}

// unsure stands for a word the shell changes before the program sees it.
const unsure = "\x00"

// plainWords returns the words of the first command in s, without their quotes.
// A redirect is not a word of the command.
func plainWords(s string) (words []string) {
	var cur strings.Builder
	in, open, changed, redirect := false, byte(0), false, false
	end := func() {
		if in && !redirect {
			if changed {
				words = append(words, unsure)
			} else {
				words = append(words, cur.String())
			}
		}
		redirect = redirect && !in
		in, changed = false, false
		cur.Reset()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		last := i+1 == len(s) || strings.IndexByte(" \t\n;|&)", s[i+1]) >= 0
		switch {
		case open != 0 && c == open:
			open = 0
		case open == '\'':
			cur.WriteByte(c)
		case c == '$' || c == '`' || c == '\\' || open == 0 && strings.IndexByte("*?[{~", c) >= 0:
			in, changed = true, true
		case open != 0:
			cur.WriteByte(c)
		case c == '\'' || c == '"':
			if in && last { // it closes a quote from before s: bash -c 'dropdb prod'
				end()
				return words
			}
			in, open = true, c
		case c == ' ' || c == '\t':
			end()
		case strings.IndexByte("\n;|&()", c) >= 0:
			if c == '&' && i > 0 && s[i-1] == '>' { // 2>&1
				continue
			}
			end()
			return words
		case c == '>' || c == '<':
			if n := cur.String(); n == "1" || n == "2" {
				in = false
				cur.Reset()
			}
			end()
			redirect = true
		default:
			in = true
			cur.WriteByte(c)
		}
	}
	changed = changed || open != 0
	end()
	return words
}

// backupFiles find the file a backup is written to, and the file a check reads.
// The first that matches decides. The name must be plain text.
var backupFiles = func() (res []*regexp.Regexp) {
	const name = `["']?([\w./~][\w./~@%+:-]*)["']?(?:[\s)"']|$)`
	for _, re := range []string{
		`^pg_dump\s(?:.*\s)?(?:-f\s*|--file[=\s]\s*)`,
		`^mysqldump\s(?:.*\s)?(?:-r\s*|--result-file[=\s]\s*)`,
		`^(?:mongodump|mongorestore)\s(?:.*\s)?--archive=`,
		`^(?:pg_dump|pg_dumpall|mysqldump|mongodump)\s(?:.*[^0-9&>])?>\s*`,
		`^pg_restore(?:\s+(?:-l|--list|-v|-F\s*\w+))*\s+`,
	} {
		res = append(res, regexp.MustCompile(re+name))
	}
	return res
}()

// halfRedirect is what is left of 2>&1 when the line is cut at the &.
var halfRedirect = regexp.MustCompile(`\s\d?>$`)

// backupFile takes the text from where a rule matched and returns the name of
// the file without its folder, since the two commands can run in different ones.
// It returns "" when it is not sure.
func backupFile(command string) string {
	if end := strings.IndexAny(command, "\n;|&"); end >= 0 {
		command = halfRedirect.ReplaceAllString(command[:end], "")
	}
	for _, re := range backupFiles {
		if m := re.FindStringSubmatch(command); m != nil {
			return path.Base(m[1])
		}
	}
	return ""
}

// backupIn finds the backup that a check of this file is about. ok is false when
// the session's backups all went to other files.
func (st gateState) backupIn(step, file string) (database string, ok bool) {
	known := file != ""
	for i := len(st.Steps) - 1; i >= 0; i-- {
		if st.Steps[i] == step {
			continue
		}
		if known && st.file(i) == file {
			return st.of(i), true
		}
		known = known && st.file(i) != ""
	}
	return "", !known || len(st.Steps) == 0
}
