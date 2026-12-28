package sop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The packages in a release carry the numbers in these files. When they are left behind, pip and NuGet see the
// number they already have and keep the old engine.
func TestPackageVersionsMatchTheChangelog(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	first := func(name, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(read(name))
		if m == nil {
			t.Fatalf("%s has no version", name)
		}
		return m[1]
	}
	want := first("CHANGELOG.md", `(?m)^## v(\d+\.\d+\.\d+)`)

	got := map[string]string{
		"VERSION":                         strings.TrimSpace(read("VERSION")),
		"bindings/csharp/VERSION":         strings.TrimSpace(read("bindings/csharp/VERSION")),
		"bindings/python/pyproject.toml":  first("bindings/python/pyproject.toml", `(?m)^version = "(.*)"`),
		"bindings/python/sop/__init__.py": first("bindings/python/sop/__init__.py", `(?m)^__version__="(.*)"`),
		"bindings/rust/Cargo.toml":        first("bindings/rust/Cargo.toml", `(?m)^version = "(.*)"`),
		"bindings/java/pom.xml":           first("bindings/java/pom.xml", `<artifactId>sop4j</artifactId>\s*<version>(.*)</version>`),
	}
	projects, err := filepath.Glob("bindings/csharp/*/*.csproj")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if m := regexp.MustCompile(`<Version>(.*)</Version>`).FindStringSubmatch(read(p)); m != nil {
			got[p] = m[1]
		}
	}
	for name, version := range got {
		if version != want {
			t.Errorf("%s says %s and the newest version in CHANGELOG.md is %s. Run ./scripts/update_version.sh %s", name, version, want, want)
		}
	}
}
