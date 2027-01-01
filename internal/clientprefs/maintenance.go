package clientprefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/relayouter/internal/datadir"
)

// Keep permission to maintain other applications outside the engine's
// importable settings. A portable copy must not carry it to a new machine.
type Maintenance struct {
	name    string
	kind    string
	Enabled bool
}

var portableMaintenance = struct {
	sync.Mutex
	grants map[string]bool
}{grants: make(map[string]bool)}

func maintenancePath() (string, error) {
	state, err := datadir.Read()
	if err != nil {
		return "", err
	}
	if state.Active == "" {
		return "", errors.New("尚未选择数据目录")
	}
	dir, err := datadir.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "maintenance-"+state.Active+".json"), nil
}

func ReadMaintenance(kind string) (Maintenance, error) {
	name, err := maintenancePath()
	if err != nil {
		return Maintenance{}, err
	}
	p := Maintenance{name: name, kind: kind}
	if datadir.Portable() {
		portableMaintenance.Lock()
		p.Enabled = portableMaintenance.grants[p.name+"/"+kind]
		portableMaintenance.Unlock()
		return p, nil
	}
	grants, err := p.read()
	p.Enabled = grants[kind]
	return p, err
}

func (p Maintenance) read() (map[string]bool, error) {
	grants := make(map[string]bool)
	b, err := steady.ReadFile(p.name)
	if errors.Is(err, os.ErrNotExist) {
		return grants, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, &grants) != nil || grants == nil {
		return nil, fmt.Errorf("客户端维护设置损坏，请检查 %s", p.name)
	}
	return grants, nil
}

func (p Maintenance) Set(enabled bool) error {
	changed := errors.New("数据目录或客户端维护设置已更改，请刷新后重试")
	name, err := maintenancePath()
	if err != nil {
		return err
	}
	if name != p.name {
		return changed
	}
	if datadir.Portable() {
		portableMaintenance.Lock()
		defer portableMaintenance.Unlock()
		key := p.name + "/" + p.kind
		if portableMaintenance.grants[key] != p.Enabled {
			return changed
		}
		portableMaintenance.grants[key] = enabled
		return nil
	}
	unlock, ok := filelock.Lock(p.name+".lock", filelock.Wait)
	if !ok {
		return errors.New("无法锁定客户端维护设置")
	}
	defer unlock()
	grants, err := p.read()
	if err != nil {
		return err
	}
	if grants[p.kind] != p.Enabled {
		return changed
	}
	if enabled == p.Enabled {
		return nil
	}
	grants[p.kind] = enabled
	b, err := json.Marshal(grants)
	if err != nil {
		return err
	}
	return steady.WriteFile(p.name, append(b, '\n'), 0600)
}
