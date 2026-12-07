package goldengate

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func OpenCoreBootMenu(raw []byte) (bool, error) {
	_, _, show, err := openCoreBootSettings(raw)
	return show, err
}

func CheckOpenCoreBootMenuVaultFiles(efiDir string) error {
	for _, name := range []string{"vault.plist", "vault.sig"} {
		path := filepath.Join(efiDir, "EFI", "OC", name)
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("cannot edit the OpenCore boot menu with EFI/OC/%s present", name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check OpenCore Vault file: %w", err)
		}
	}
	return nil
}

func ConfigureOpenCoreBootMenu(raw []byte, show bool) ([]byte, bool, int, error) {
	misc, boot, previous, err := openCoreBootSettings(raw)
	if err != nil {
		return nil, false, 0, err
	}
	security, err := misc["Security"].dict()
	if err != nil {
		return nil, false, 0, fmt.Errorf("OpenCore boot menu editing requires explicit Misc.Security.Vault=Optional: %w", err)
	}
	vault := security["Vault"]
	if vault == nil {
		return nil, false, 0, errors.New("OpenCore boot menu editing requires explicit Misc.Security.Vault=Optional")
	}
	if vault.name != "string" || len(vault.children) != 0 || vault.text != "Optional" {
		return nil, false, 0, fmt.Errorf("cannot edit the OpenCore boot menu with Misc.Security.Vault=%q; use Vault=Optional", vault.text)
	}
	t := boot["Timeout"]
	if t == nil || t.name != "integer" || len(t.children) != 0 {
		return nil, false, 0, errors.New("OpenCore Misc.Boot.Timeout must be an integer")
	}
	if _, err := strconv.Atoi(strings.TrimSpace(t.text)); err != nil {
		return nil, false, 0, fmt.Errorf("invalid OpenCore Misc.Boot.Timeout: %w", err)
	}
	timeout := 3
	if show {
		timeout = 15
	}
	type edit struct {
		node  *plistElement
		value string
	}
	edits := []edit{
		{boot["ShowPicker"], "<" + strconv.FormatBool(show) + "/>"},
		{t, "<integer>" + strconv.Itoa(timeout) + "</integer>"},
	}
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(a.node.start, b.node.start) })
	var result bytes.Buffer
	var cursor int64
	for _, edit := range edits {
		result.Write(raw[cursor:edit.node.start])
		result.WriteString(edit.value)
		cursor = edit.node.end
	}
	result.Write(raw[cursor:])
	return result.Bytes(), previous, timeout, nil
}

func openCoreBootSettings(raw []byte) (misc, boot map[string]*plistElement, showPicker bool, err error) {
	config, err := readPlist(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, false, err
	}
	misc, err = config["Misc"].dict()
	if err != nil {
		return nil, nil, false, fmt.Errorf("OpenCore Misc: %w", err)
	}
	boot, err = misc["Boot"].dict()
	if err != nil {
		return nil, nil, false, fmt.Errorf("OpenCore Misc.Boot: %w", err)
	}
	show := boot["ShowPicker"]
	if show == nil || (show.name != "true" && show.name != "false") || len(show.children) != 0 || strings.TrimSpace(show.text) != "" {
		return nil, nil, false, errors.New("OpenCore Misc.Boot.ShowPicker must be a boolean")
	}
	return misc, boot, show.name == "true", nil
}
