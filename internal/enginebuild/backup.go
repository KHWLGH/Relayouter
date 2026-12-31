package main

// Keep the upstream snapshot codec, folder selection and restoration code.
// Only Relayouter's schedule and files belong to its retention policy.
func adaptAuto(s string) string {
	s = replace(s, `"github.com/yetone/magpie/internal/edit"`, `"github.com/yetone/magpie/internal/edit"
		"github.com/yetone/magpie/internal/filelock"`)
	s = replace(s, `filepath.Join(settings.Dir(), "autobackup.json")`,
		`filepath.Join(settings.Dir(), "relayouter-autobackup.json")`)
	s = replace(s, section(s, "// LoadAuto reads", "// SaveAuto writes"), relayAutoLoad)
	s = replace(s, "func SaveAuto(c AutoConfig) error {", `func SaveAuto(c AutoConfig) error {
		autoMu.Lock()
		defer autoMu.Unlock()
		path := autoPath()
		unlock, held := filelock.Lock(path+".lock", filelock.Wait)
		if !held {
			return errors.New("cannot lock Relayouter backup settings")
		}
		defer unlock()
		if err := writeAutoConfig(path, c); err != nil {
			return err
		}
		autoChecked = time.Time{}
		return nil
	}

	func validateAutoConfig(c AutoConfig) error {`)
	// Both migration and explicit saves go through the original validation.
	s = replace(s, "data, err := json.MarshalIndent(c,", `return nil
	}

	func writeAutoConfig(path string, c AutoConfig) error {
		if err := validateAutoConfig(c); err != nil {
			return err
		}
		data, err := json.MarshalIndent(c,`)
	s = replace(s, section(s, "if err := os.MkdirAll(settings.Dir(), 0o755);", "// AutoBackup is"), `if edit.IsLink(path) || edit.IsHardLink(path) {
			return errors.New("unsafe Relayouter backup settings file")
		}
		return edit.WritePrivate(path, append(data, '\n'))
	}

	`)

	// The original client must not collect these files during its own pruning.
	// Keep the noncapturing prefix out of scanAuto's submatch indices.
	s = replace(s, "^magpie-", "^(?:magpie|relayouter)-")
	s = replace(s, `".magpie-backup-*.tmp"`, `".relayouter-backup-*.tmp"`)
	s = replace(s, `"magpie-" + stamp`, `"relayouter-" + stamp`)
	s = replace(s, `"magpie-%s-%d-%s.json"`, `"relayouter-%s-%d-%s.json"`)
	s = replace(s, section(s, "// pruneAuto keeps", "// autoCollect is"), relayAutoPrune)
	s = replace(s, `return b.Reason == ReasonAuto`, `return b.Reason == ReasonAuto && relaySnapshot(b)`)
	s = replace(s, `AutoTick(time.Now(), "magpie")`, `AutoTick(time.Now(), "Relayouter")`)
	s = replace(s, `s.UpdateProxy, s.UpdateProxyCustom = "", ""`, `s.UpdateProxy, s.UpdateProxyCustom = "", ""
		s.OTel = settings.OTel{}`)
	return s
}

// LoadAuto is also called from AutoTick, AutoNow and AutoRestore with autoMu
// held. Use the file lock alone for the first read, never call SaveAuto here.
const relayAutoLoad = `
func LoadAuto() (AutoConfig, error) {
	path := autoPath()
	if c, err := readAutoConfig(path); !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	unlock, held := filelock.Lock(path+".lock", filelock.Wait)
	if !held {
		return AutoConfig{}, errors.New("cannot lock Relayouter backup settings")
	}
	defer unlock()
	if c, err := readAutoConfig(path); !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	c, err := readAutoConfig(filepath.Join(settings.Dir(), "autobackup.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return AutoConfig{}, err
	}
	// Persist defaults too. A later change in Magpie cannot opt this
	// client into copying sign-ins or change the folder it prunes.
	if err := writeAutoConfig(path, c); err != nil {
		return AutoConfig{}, err
	}
	return c, nil
}

func readAutoConfig(path string) (AutoConfig, error) {
	if edit.IsLink(path) || edit.IsHardLink(path) {
		return AutoConfig{}, errors.New("unsafe backup settings file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return AutoConfig{}, err
	}
	var c *AutoConfig
	if json.Unmarshal(edit.TrimBOM(data), &c) != nil || c == nil || validateAutoConfig(*c) != nil {
		return AutoConfig{}, errors.New("invalid backup settings")
	}
	return *c, nil
}

`

const relayAutoPrune = `
func relaySnapshot(b AutoBackup) bool {
	return strings.HasPrefix(b.Name, "relayouter-") &&
		(b.App == "Relayouter" || strings.HasPrefix(b.App, "Relayouter "))
}

var relayTempName = lazyre.New("^\\.relayouter-backup-[0-9]{1,10}\\.tmp$")

// Retention counts only verified Relayouter snapshots of this kind. Old
// Magpie files, damaged files and cloud placeholders may still be needed.
func pruneAuto(dir, reason string, keep int, now time.Time) {
	es, err := scanAuto(dir)
	if err != nil {
		return
	}
	for _, e := range es {
		if !e.ok || e.reason != reason || !relaySnapshot(e.b) {
			continue
		}
		if keep > 0 {
			keep--
			continue
		}
		os.Remove(filepath.Join(dir, e.file))
	}
	// A custom folder can contain glob metacharacters. Inspect literal
	// entries in that folder only, using the numeric CreateTemp suffix.
	files, _ := os.ReadDir(dir)
	for _, entry := range files {
		if !relayTempName.MatchString(entry.Name()) {
			continue
		}
		if fi, err := entry.Info(); err == nil && fi.Mode().IsRegular() && now.Sub(fi.ModTime()) > time.Hour {
			os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

`
