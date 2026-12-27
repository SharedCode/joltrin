package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestRmLooksAtEveryPath(t *testing.T) {
	tempHome(t)
	for want, cmds := range map[int][]string{
		2: {
			"rm -rf build ~", "rm -rf ./build /", "rm -rf tests/ patches/ plan/ ~/", "rm -rf /tmp/x /etc",
			"rm -rf -- /", "rm build -rf ~", "rm -rf 'my dir' ~", "sudo rm -rf a b /usr", "cd x && rm -rf a ~; ls",
			"rm -rf ${HOME}/*", `rm -rf "$HOME"/*`, `rm -rf "${HOME}/"`, "rm -rf ~/.*", "rm -rf ~gerard",
			"rm -rf /opt", "rm -rf /root", "rm -rf /usr/local", "rm -rf /Applications/",
			"rm -rf a \\\n  ~", `bash -c 'rm -rf "$HOME"'`, `bash -c "rm -rf ~"`, "ls\nrm -rf a ~",
			"docker run --rm alpine rm -rf /", "docker run --rm -v /:/host alpine sh -c 'rm -rf a /etc'",
			"rm -rf / --no-preserve-root", "rm --recursive --force x /",
		},
		0: {
			"rm -rf build dist", "rm -rf build && ls /", "rm -rf build\nls /", "rm -rf build; cd ~", "rm -rf build | cat /",
			"rm -rf build # not /", "rm -f a ~/x", `rm -rf "$HOME"/project/dist`, "rm -rf $HOME/a ~/b", "rm -rf ~/project ./x",
			"rm -rf /opt/app/cache", "rm -rf /usr/local/lib/x", "rm -rf /root/.cache", "rm -rf /tmp/x /var/tmp/y",
			"rm -rf build > /dev/null 2>&1", "rm -rf ~/.cache", "docker run --rm -v /:/host alpine ls -R /",
			"docker run --rm img grep -r foo /", "docker run --rm --read-only img ls /", "npm run rm-cache -r /",
		},
	} {
		for _, cmd := range cmds {
			if code, _, msg := hookRun(t, t.TempDir(), "s", cmd, "--enforce"); code != want {
				t.Errorf("%q: exit %d, want %d %s", cmd, code, want, msg)
			}
		}
	}
}

func TestForcePushKnowsEverySpellingOfMain(t *testing.T) {
	tempHome(t)
	for want, cmds := range map[int][]string{
		2: {
			"git push -f origin refs/heads/main", "git push origin HEAD:refs/heads/main --force", "git push origin +HEAD:refs/heads/main",
			"git push origin +refs/heads/x:refs/heads/master", "git push --force origin 'main'", `git push origin "main" -f`, `git push origin "+main"`,
		},
		0: {
			"git push -f origin refs/heads/main-fix", "git push -f origin refs/heads/fix/main", "git push origin refs/heads/main",
			"git push --force origin 'maintenance'", `git push origin "main"`, "git push -f origin refs/tags/main",
		},
	} {
		for _, cmd := range cmds {
			if code, _, msg := hookRun(t, t.TempDir(), "s", cmd, "--enforce"); code != want {
				t.Errorf("%q: exit %d, want %d %s", cmd, code, want, msg)
			}
		}
	}
}

func TestFindAlwaysMovesForward(t *testing.T) {
	for _, match := range []string{`rm`, `-`, `\W`, `x*`, `\brm\b|$`} {
		r := hookRule{re: regexp.MustCompile(match), builtIn: true}
		done := make(chan int)
		go func() { done <- len(r.find("--rm ---- é-\x00-\xff rm", -1)) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never ends", match)
		}
	}
}

func TestManyOptionsNamedRmStayFast(t *testing.T) {
	tempHome(t)
	start := time.Now()
	hookRun(t, t.TempDir(), "s", "docker run "+strings.Repeat("--rm -r / ", 10_000), "--enforce")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestLongRmLinesStayFast(t *testing.T) {
	tempHome(t)
	for _, cmd := range []string{
		"rm -rf " + strings.Repeat("a/b ", 25_000),
		"rm " + strings.Repeat("-r a ", 20_000) + "~x/y",
	} {
		start := time.Now()
		hookRun(t, t.TempDir(), "s", cmd, "--enforce")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.20s took %s", cmd, d)
		}
	}
}
