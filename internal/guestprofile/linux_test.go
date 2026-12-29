package guestprofile

import (
	"os/exec"
	"strings"
	"testing"
)

func TestLinuxAccountsAndRoles(t *testing.T) {
	p, e := New(Options{Username: "alex", BrowserUsername: "web"})
	if e != nil {
		t.Fatal(e)
	}
	s := p.Linux(`User=cage-browser
Group=cage-audio
User=cage
sudo -H -u cage cat /home/cage/file
sudo useradd --create-home --shell /bin/bash cage-browser
cage-browser ALL=(cage) NOPASSWD: /usr/local/bin/tool
systemctl restart cage-browser.service
message['source'] = 'cage-browser'
account = pwd.getpwnam(user)
[ "$(id -un)" = cage ]
[ "$(id -un)" = cage-browser ]
path = cage / "routes"
`)
	for _, want := range []string{
		"User=web\n", "Group=cage-audio\n", "User=alex\n", "-u alex cat /home/alex/file",
		"/bin/bash web", "web ALL=(alex)", "restart cage-browser.service",
		"message['source'] = 'cage-browser'", "'cage': 'alex', 'cage-browser': 'web'",
		`[ "$(id -un)" = alex ]`, `[ "$(id -un)" = web ]`, `path = cage / "routes"`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if p.Linux(s) != s {
		t.Fatal("rendering is not idempotent")
	}
}

func TestLinuxDimensionsAndBrowser(t *testing.T) {
	p, e := New(Options{AudioName: "speakers", AudioDescription: "My Audio", ExtensionName: "My Tabs", WebGL: "disabled", Canvas: "blocked"})
	if e != nil {
		t.Fatal(e)
	}
	s := p.Linux(`load-module module-null-sink sink_name=cage_output sink_properties=device.description=Cage
set-default-source cage_output.monitor
const flags = ["--no-first-run", "--window-size=1440,900"];
const directory = "/usr/local/lib/cage-split";
{"name": "Cage browser panes"}
`)
	for _, want := range []string{"sink_name=speakers", "speakers.monitor", "--disable-webgl", "--disable-reading-from-canvas", "browser-panes-" + p.ExtensionSuffix, `"name": "My Tabs"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if p.Linux(s) != s {
		t.Fatal("browser flags duplicated")
	}
}

func TestLiteralOptionsDoNotChangeShellGrammar(t *testing.T) {
	p, e := New(Options{Username: "alpha", BrowserUsername: "beta", AudioDescription: "Desktop (USB)", ExtensionName: "Tab Tools"})
	if e != nil {
		t.Fatal(e)
	}
	s := p.Linux("sudo -u cage-browser true\ncat <<'PULSE'\nload-module module-null-sink sink_name=cage_output sink_properties=device.description=Cage\nPULSE\n")
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(s)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("invalid generated shell: %v %s", e, b)
	}
}
