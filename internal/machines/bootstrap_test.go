package machines

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func laptopData() map[string]any {
	return map[string]any{
		"githubHandle": "morrie", "githubId": "42", "personalName": "Morrie",
		"workEmail": "m@acme.example", "workName": "Morrie A", "sidebizEmail": "m@side.example", "sidebizName": "Morrie S",
		"includeAgents": true, "agentsRepo": "", "lifecycleRepo": "", "meshProvider": "meshnet", "netbirdManagementUrl": "",
		"bitwardenUrl": "https://bw.example", "slackTeamId": "T1",
	}
}

func TestBootstrapTOMLWork(t *testing.T) {
	m := Machine{Name: "acme-dev", Scope: "work/acme"}
	got := BootstrapTOML(laptopData(), m, "Europe/Amsterdam", "en_US.UTF-8")
	for _, want := range []string{
		`machine = "remote"`, `scope = "work/acme"`, `machineName = "acme-dev"`, `githubHandle = "morrie"`, `githubId = "42"`,
		`personalName = "Morrie"`, `workEmail = "m@acme.example"`, `workName = "Morrie A"`, `includeAgents = "true"`,
		`meshProvider = "netbird"`, `generateSshKey = "false"`, `useBitwarden = "false"`,
		`timezone = "Europe/Amsterdam"`, `locale = "en_US.UTF-8"`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	for _, not := range []string{"sidebiz", "agentsRepo", "lifecycleRepo", "netbirdManagementUrl", "bitwardenUrl", "slack"} {
		if strings.Contains(got, not) {
			t.Errorf("%s must not be in:\n%s", not, got)
		}
	}
}

func TestBootstrapTOMLOtherScopes(t *testing.T) {
	side := BootstrapTOML(laptopData(), Machine{Name: "s", Scope: "sidebiz/x"}, "", "")
	if !strings.Contains(side, `sidebizEmail = "m@side.example"`) || !strings.Contains(side, `sidebizName = "Morrie S"`) || strings.Contains(side, "workEmail") {
		t.Errorf("sidebiz:\n%s", side)
	}
	if strings.Contains(side, "timezone") || strings.Contains(side, "locale") {
		t.Errorf("empty values written:\n%s", side)
	}
	pers := BootstrapTOML(laptopData(), Machine{Name: "p", Scope: "personal/y"}, "", "")
	if strings.Contains(pers, "workEmail") || strings.Contains(pers, "sidebizEmail") || !strings.Contains(pers, `scope = "personal/y"`) {
		t.Errorf("personal:\n%s", pers)
	}
	if got := BootstrapTOML(nil, Machine{Name: "p", Scope: "personal/y"}, "", ""); !strings.Contains(got, `machine = "remote"`) {
		t.Errorf("nil data:\n%s", got)
	}
}

func TestLaptopTimezone(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "localtime")
	os.Symlink("/var/db/timezone/zoneinfo/Europe/Amsterdam", link)
	old := localtimePath
	localtimePath = link
	t.Cleanup(func() { localtimePath = old })
	if got := laptopTimezone(); got != "Europe/Amsterdam" {
		t.Errorf("timezone = %q", got)
	}
	localtimePath = filepath.Join(dir, "missing")
	if got := laptopTimezone(); got != "" {
		t.Errorf("missing link: %q", got)
	}
}

func TestBootstrapUsesStoredDataTimezoneAndLang(t *testing.T) {
	w, d, _ := newWorld(t)
	os.MkdirAll(filepath.Join(d.Home, ".config", "chezmoi"), 0o755)
	os.WriteFile(filepath.Join(d.Home, ".config", "chezmoi", "chezmoi.toml"), []byte("[data]\ngithubHandle = \"morrie\"\nworkName = \"Morrie A\"\n"), 0o644)
	link := filepath.Join(t.TempDir(), "localtime")
	os.Symlink("/usr/share/zoneinfo/UTC", link)
	old := localtimePath
	localtimePath = link
	t.Cleanup(func() { localtimePath = old })
	t.Setenv("LANG", "nl_NL.UTF-8")
	m := acme()
	if err := bootstrapBox(t.Context(), d, m, true, d.Out); err != nil {
		t.Fatal(err)
	}
	got := w.boxes["acme-dev"].bootstrap
	for _, want := range []string{`githubHandle = "morrie"`, `workName = "Morrie A"`, `timezone = "UTC"`, `locale = "nl_NL.UTF-8"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s:\n%s", want, got)
		}
	}
}

func TestBootstrapDoneComparesVersionAndAnswers(t *testing.T) {
	w, d, _ := newWorld(t)
	m := acme()
	if ok, err := bootstrapDone(t.Context(), d, m); ok || err != nil {
		t.Fatalf("fresh box: %v %v", ok, err)
	}
	if err := bootstrapBox(t.Context(), d, m, true, d.Out); err != nil {
		t.Fatal(err)
	}
	if ok, err := bootstrapDone(t.Context(), d, m); !ok || err != nil {
		t.Fatalf("after bootstrap: %v %v", ok, err)
	}
	w.boxes["acme-dev"].bootstrap = "machine = \"remote\"\n# stale\n"
	if ok, _ := bootstrapDone(t.Context(), d, m); ok {
		t.Fatal("changed answers still count as done")
	}
	m.Athome = "v0.5.0"
	w.boxes["acme-dev"].bootstrap = d.bootstrapTOML(m)
	if ok, _ := bootstrapDone(t.Context(), d, m); ok {
		t.Fatal("another pinned tag counts as done")
	}
	w.box("acme-dev").down = true
	if _, err := bootstrapDone(t.Context(), d, m); err == nil {
		t.Fatal("unreachable box is not an error")
	}
}

func TestBootstrapTOMLForcesNetbirdWhateverTheLaptopUses(t *testing.T) {
	for _, laptop := range []any{"meshnet", "none", nil, "netbird"} {
		data := laptopData()
		data["meshProvider"] = laptop
		got := BootstrapTOML(data, Machine{Name: "b", Scope: "work/acme"}, "", "")
		if !strings.Contains(got, `meshProvider = "netbird"`+"\n") || strings.Count(got, "meshProvider") != 1 {
			t.Errorf("laptop %v:\n%s", laptop, got)
		}
	}
}

func TestBootstrapTOMLEscapesAndFiltersValues(t *testing.T) {
	data := laptopData()
	data["personalName"] = "A \"B\" \\ C\nD\te\x01"
	data["githubHandle"] = `x" = "y`
	m := Machine{Name: "acme-dev", Scope: "work/acme"}
	got := BootstrapTOML(data, m, "Europe/Amsterdam", "en_US.UTF-8")
	var back map[string]string
	if _, err := toml.Decode(got, &back); err != nil {
		t.Fatalf("not valid TOML: %v\n%s", err, got)
	}
	if back["personalName"] != data["personalName"] || back["githubHandle"] != data["githubHandle"] {
		t.Errorf("round trip: %q %q", back["personalName"], back["githubHandle"])
	}
	if back["githubId"] != "42" || back["timezone"] != "Europe/Amsterdam" || back["locale"] != "en_US.UTF-8" {
		t.Errorf("other values changed: %v", back)
	}

	for _, tz := range []string{`Europe/"x`, "a b", "x\ny", "a\\b"} {
		if s := BootstrapTOML(data, m, tz, ""); strings.Contains(s, "timezone") {
			t.Errorf("timezone %q written:\n%s", tz, s)
		}
	}
	for _, loc := range []string{`en"x`, "a b", "x\ny", "a/b"} {
		if s := BootstrapTOML(data, m, "", loc); strings.Contains(s, "locale") {
			t.Errorf("locale %q written:\n%s", loc, s)
		}
	}
	if s := BootstrapTOML(data, m, "Etc/GMT+5", "de_DE@euro"); !strings.Contains(s, `timezone = "Etc/GMT+5"`) || !strings.Contains(s, `locale = "de_DE@euro"`) {
		t.Errorf("valid values dropped:\n%s", s)
	}
}

func TestBootstrapBoxNotesWhenTimezoneOrLocaleIsLeftOut(t *testing.T) {
	w, d, out := newWorld(t)
	link := filepath.Join(t.TempDir(), "localtime")
	os.Symlink(`/usr/share/zoneinfo/Bad"Zone`, link)
	old := localtimePath
	localtimePath = link
	t.Cleanup(func() { localtimePath = old })
	t.Setenv("LANG", "en US")
	if err := bootstrapBox(t.Context(), d, acme(), true, d.Out); err != nil {
		t.Fatal(err)
	}
	got := w.boxes["acme-dev"].bootstrap
	if strings.Contains(got, "timezone") || strings.Contains(got, "locale") {
		t.Errorf("bad values sent:\n%s", got)
	}
	for _, want := range []string{"note: timezone", "note: locale"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
}
