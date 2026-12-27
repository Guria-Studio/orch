package judge

import "github.com/Guria-Studio/orch/internal/approvals"

// Choice is the person's own, per project folder: whether the judge runs, where
// and with which model.
type Choice struct {
	On          bool   `json:"on"`
	Destination string `json:"destination"`
	Model       string `json:"model"`
}

// projects is the part of the personal file that holds the choices.
const projects = "projects"

// Choice is the person's choice for the project key (approvals.ProjectKey);
// false when they have not chosen.
func (p Person) Choice(key string) (Choice, bool) {
	all, _ := p.raw[projects].(map[string]any)
	e, ok := all[key].(map[string]any)
	if !ok {
		return Choice{}, false
	}
	on, _ := e["on"].(bool)
	destination, _ := e["destination"].(string)
	model, _ := e["model"].(string)
	c := Choice{On: on, Destination: destination, Model: model}
	if approvals.ValidJudge(c.Destination, c.Model) != nil {
		return Choice{}, false
	}
	return c, true
}

// SetChoice writes the person's choice for the project key. Off keeps the
// choice, the key and the approval.
func SetChoice(path, key string, c Choice) error {
	if err := approvals.ValidJudge(c.Destination, c.Model); err != nil {
		return err
	}
	return edit(path, func(raw map[string]any) error {
		all, _ := raw[projects].(map[string]any)
		if all == nil {
			all = map[string]any{}
		}
		all[key] = map[string]any{"on": c.On, "destination": c.Destination, "model": c.Model}
		raw[projects] = all
		return nil
	})
}

// Selected is what a screen or command shows: the person's choice, else the
// project's suggestion, off. Alone a suggestion turns nothing on.
func (p Person) Selected(key, destination, model string) Choice {
	if c, ok := p.Choice(key); ok {
		return c
	}
	if DefaultModel(destination) == "" {
		return Choice{}
	}
	if model == "" {
		model = DefaultModel(destination)
	}
	return Choice{Destination: destination, Model: model}
}
