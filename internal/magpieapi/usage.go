package magpieapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A nil list leaves that part of the layout alone. An explicit [] clears it.
type usageArrangement struct {
	Order         []string                   `json:"order,omitzero"`
	PanelHidden   []string                   `json:"panelHidden,omitzero"`
	AgentsHidden  []string                   `json:"agentsHidden,omitzero"`
	CardsHidden   []string                   `json:"cardsHidden,omitzero"`
	WindowsHidden []string                   `json:"windowsHidden,omitzero"`
	Count         *clientCount               `json:"count,omitempty"`
	Look          *clientLook                `json:"look,omitempty"`
	Bound         *struct{ From, To string } `json:"bound,omitempty"`
}

type clientCount struct {
	Client string `json:"client"`
	As     string `json:"as"`
}

type clientLook struct {
	Client string `json:"client"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
}

func (c Client) CountClient(ctx context.Context, client, as string) error {
	in := usageArrangement{Count: &clientCount{Client: client, As: as}}
	return c.arrangeUsage(ctx, in)
}

func (c Client) SetClientLook(ctx context.Context, client, name, icon string) error {
	in := usageArrangement{Look: &clientLook{Client: client, Name: name, Icon: icon}}
	return c.arrangeUsage(ctx, in)
}

func (c Client) arrangeUsage(ctx context.Context, in usageArrangement) error {
	if c.Handler != nil {
		return c.Call(ctx, "usage/arrange", nil, in, nil)
	}
	return localChange(ctx, in.save)
}

// Resolve agents (including plugins) and icons outside the settings lock.
// Check bindings against the latest layout and commit all fields together.
func (in *usageArrangement) save() error {
	if in.Count != nil {
		if err := in.Count.normalize(); err != nil {
			return err
		}
	}
	if in.Look != nil {
		if err := in.Look.normalize(); err != nil {
			return err
		}
	}
	return settings.Edit(func(s *settings.Settings) error {
		if b := in.Bound; b != nil {
			if err := bindUsage(s, strings.TrimSpace(b.From), strings.TrimSpace(b.To)); err != nil {
				return err
			}
		}
		if count := in.Count; count != nil {
			s.ClientAgents = setUsageValue(s.ClientAgents, count.Client, count.As)
		}
		if look := in.Look; look != nil {
			s.ClientLooks = setUsageValue(s.ClientLooks, look.Client, settings.ClientLook{Name: look.Name, Icon: look.Icon})
		}
		if in.Order != nil {
			s.UsageOrder = in.Order
		}
		if in.PanelHidden != nil {
			s.PanelUsageHidden = in.PanelHidden
		}
		if in.AgentsHidden != nil {
			s.UsageAgentsHidden = in.AgentsHidden
		}
		if in.CardsHidden != nil {
			s.UsageCardsHidden = in.CardsHidden
		}
		if in.WindowsHidden != nil {
			s.UsageWindowsHidden = in.WindowsHidden
		}
		return nil
	})
}

// settings.Edit supplies an owned copy. The zero value removes an override.
func setUsageValue[T comparable](values map[string]T, key string, value T) map[string]T {
	var zero T
	if value == zero {
		delete(values, key)
		return values
	}
	if values == nil {
		values = make(map[string]T)
	}
	values[key] = value
	return values
}

func (count *clientCount) normalize() error {
	client := strings.TrimSpace(count.Client)
	if client == "" {
		return errors.New("no client to count")
	}
	count.Client = strings.ToLower(client)
	count.As = strings.TrimSpace(count.As)
	if count.As == "" {
		return nil
	}
	if usage.IsAgent(client) || client == "other" || usage.AgentOf(client) == "magpie" || strings.HasPrefix(count.Client, "magpie") {
		return fmt.Errorf("%s is counted on its own", client)
	}
	if !usage.IsAgent(count.As) || count.As == "magpie" {
		return fmt.Errorf("%s is not an agent magpie knows", count.As)
	}
	return nil
}

func (look *clientLook) normalize() error {
	client := strings.TrimSpace(look.Client)
	if client == "" {
		return errors.New("no client to name")
	}
	lower := strings.ToLower(client)
	if usage.IsAgent(client) || usage.IsAgent(lower) || usage.AgentOf(client) == "magpie" || strings.HasPrefix(lower, "magpie") {
		return fmt.Errorf("%s is named by magpie", client)
	}
	look.Client = client
	look.Name = strings.Join(strings.Fields(look.Name), " ")
	if look.Name == "" {
		look.Icon = ""
		return nil
	}
	if r := []rune(look.Name); len(r) > 48 {
		look.Name = strings.TrimSpace(string(r[:48]))
	}
	look.Icon = strings.TrimSpace(look.Icon)
	if look.Icon != "" {
		var path string
		if name, ok := strings.CutPrefix(look.Icon, "file:"); ok {
			path = provider.IconFile(name)
		}
		if _, err := os.Stat(path); path == "" || err != nil {
			return fmt.Errorf("not an icon magpie keeps: %s", look.Icon)
		}
	}
	return nil
}

// A provider may be a parent or a child, never both.
func bindUsage(s *settings.Settings, from, to string) error {
	if from == "" {
		return errors.New("no provider to bind")
	}
	if to != "" {
		if from == to {
			return fmt.Errorf("%s can't be shown inside its own card", from)
		}
		if parent, ok := s.UsageBound[to]; ok {
			return fmt.Errorf("%s is shown inside %s already", to, parent)
		}
		for child, parent := range s.UsageBound {
			if parent == from {
				return fmt.Errorf("%s shows %s inside its card", from, child)
			}
		}
	}
	s.UsageBound = setUsageValue(s.UsageBound, from, to)
	return nil
}
