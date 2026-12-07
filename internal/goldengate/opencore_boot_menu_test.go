package goldengate

import (
	"strings"
	"testing"
)

func TestConfigureOpenCoreBootMenu(t *testing.T) {
	const input = `<?xml version="1.0"?><plist version="1.0"><dict>
<key>Kernel</key><dict><key>Add</key><array/></dict>
<key>Misc</key><dict><key>Boot</key><dict>
<key>Timeout</key><integer>8</integer><!-- keep -->
<key>ShowPicker</key><true />
<key>PickerMode</key><string>Builtin</string><key>HideAuxiliary</key><true/>
<key>PollAppleHotKeys</key><true/><key>LauncherOption</key><string>Disabled</string><key>AllowSetDefault</key><true/>
</dict><key>Security</key><dict><key>Vault</key><string>Optional</string></dict></dict><key>NVRAM</key><dict><key>Add</key><dict/></dict></dict></plist>`
	for _, tc := range []struct {
		show    bool
		timeout int
		want    string
	}{
		{false, 3, strings.NewReplacer("<true />", "<false/>", "<integer>8</integer>", "<integer>3</integer>").Replace(input)},
		{true, 15, strings.NewReplacer("<true />", "<true/>", "<integer>8</integer>", "<integer>15</integer>").Replace(input)},
	} {
		updated, previous, timeout, err := ConfigureOpenCoreBootMenu([]byte(input), tc.show)
		if err != nil || !previous || timeout != tc.timeout || string(updated) != tc.want {
			t.Fatalf("configure %v: previous=%v timeout=%d err=%v\n%s", tc.show, previous, timeout, err, updated)
		}
		if show, err := OpenCoreBootMenu(updated); err != nil || show != tc.show {
			t.Fatalf("read boot menu: %v, %v", show, err)
		}
	}
	for _, tc := range []struct{ old, invalid, want string }{
		{"<key>Misc</key>", "<key>Other</key>", "Misc"},
		{"<key>Boot</key>", "<key>Other</key>", "Misc.Boot"},
		{"<key>ShowPicker</key><true />", "", "ShowPicker"},
		{"<true />", "<string>true</string>", "ShowPicker"},
		{"<integer>8</integer>", "<integer>no</integer>", "Timeout"},
		{"<key>Timeout</key><integer>8</integer>", "", "Timeout"},
		{"<key>ShowPicker</key>", "<key>Timeout</key>", "duplicate"},
	} {
		raw := []byte(strings.Replace(input, tc.old, tc.invalid, 1))
		updated, _, _, err := ConfigureOpenCoreBootMenu(raw, false)
		if updated != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("configure malformed plist (%q): %q, %v", tc.invalid, updated, err)
		}
	}
}
