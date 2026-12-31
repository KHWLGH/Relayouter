package main

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// Even a portable Magpie registers magpie:// on startup. Snapshot just the
// four values registerScheme writes and remove only empty keys it created.
type schemeValue struct {
	path, name, written string
	original            string
	kind                uint32
}

type schemeState struct {
	values  []schemeValue
	missing []string
}

const protocolKey = `Software\Classes\magpie`

func saveScheme(exe string) (schemeState, error) {
	var state schemeState
	icon := protocolKey + `\DefaultIcon`
	shell := protocolKey + `\shell`
	open := shell + `\open`
	command := open + `\command`
	state.values = []schemeValue{
		{path: command, written: `"` + exe + `" "%1"`},
		{path: icon, written: `"` + exe + `",0`},
		{path: protocolKey, written: "URL:magpie"},
		{path: protocolKey, name: "URL Protocol"},
	}
	for _, path := range []string{command, open, shell, icon, protocolKey} {
		key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			state.missing = append(state.missing, path)
			continue
		}
		if err != nil {
			return state, err
		}
		defer key.Close()
		for i := range state.values {
			value := &state.values[i]
			if value.path != path {
				continue
			}
			old, kind, err := key.GetStringValue(value.name)
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			if err != nil {
				return state, err
			}
			value.original, value.kind = old, kind
		}
	}
	return state, nil
}

func (v schemeValue) reset() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, v.path, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	current, kind, err := key.GetStringValue(v.name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if current != v.written || kind != registry.SZ || current == v.original && kind == v.kind {
		return nil
	}
	switch v.kind {
	case registry.SZ:
		return key.SetStringValue(v.name, v.original)
	case registry.EXPAND_SZ:
		return key.SetExpandStringValue(v.name, v.original)
	default:
		return key.DeleteValue(v.name)
	}
}

func (s schemeState) restore() error {
	var problems []error
	for _, value := range s.values {
		if err := value.reset(); err != nil {
			problems = append(problems, fmt.Errorf("restore %s: %w", value.path, err))
		}
	}
	for _, path := range s.missing {
		key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.READ)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		info, err := key.Stat()
		key.Close()
		if err != nil {
			return err
		}
		if info.SubKeyCount == 0 && info.ValueCount == 0 {
			if err = registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}
