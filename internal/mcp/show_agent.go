package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveAgent passes a Chart or a Table through as the agent's own data
// (Source "agent", PRD 004 FR-20, FR-21): nothing is read from orch, and the
// window draws it under the "Data from the agent" mark. show.Validate held
// every cap; what JSON Schema cannot say — that every series has a value
// per label, every row a cell per column — is checked here, so a mismatched
// input fails the call and nothing reaches the bridge.
func (s *server) resolveAgent(in json.RawMessage) (show.Shown, error) {
	var head struct {
		Component string `json:"component"`
	}
	if err := json.Unmarshal(in, &head); err != nil {
		return show.Shown{}, err
	}
	var data any
	switch head.Component {
	case show.Chart:
		var req show.ChartIn
		if err := json.Unmarshal(in, &req); err != nil {
			return show.Shown{}, err
		}
		for i, sr := range req.Series {
			if len(sr.Values) != len(req.Labels) {
				return show.Shown{}, fmt.Errorf("chart: series %d (%q) has %d values for %d labels; give one value per label", i+1, sr.Name, len(sr.Values), len(req.Labels))
			}
		}
		data = req.ChartData
	case show.Table:
		var req show.TableIn
		if err := json.Unmarshal(in, &req); err != nil {
			return show.Shown{}, err
		}
		if req.Rows == nil {
			req.Rows = [][]string{}
		}
		for i, r := range req.Rows {
			if len(r) != len(req.Columns) {
				return show.Shown{}, fmt.Errorf("table: row %d has %d cells for %d columns; give one cell per column", i+1, len(r), len(req.Columns))
			}
		}
		data = req.TableData
	default:
		return show.Shown{}, fmt.Errorf("component %q is not the agent's data", head.Component)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the %s: %w", head.Component, err)
	}
	return show.Shown{Component: head.Component, Source: show.SourceAgent, Data: raw}, nil
}
