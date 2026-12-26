package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// MergedMarker is what MarkMerged needs of the database.
type MergedMarker interface {
	TransitionWith(ctx context.Context, id string, to model.Status, build func(model.Status, []json.RawMessage) ([]state.Note, error)) error
}

var errAlreadyMarked = errors.New("the task already carries the merge")

// MarkMerged moves a task whose PR was merged to done, with the note that
// says so, once: it reports false, writing nothing, when the task already
// carries it. Accept and the run's poller both go through it, so when both
// see one merge only one records its event.
func MarkMerged(ctx context.Context, b MergedMarker, taskID, prURL, author string) (bool, error) {
	body := "PR merged: " + prURL
	err := b.TransitionWith(ctx, taskID, model.StatusDone, func(_ model.Status, comments []json.RawMessage) ([]state.Note, error) {
		for _, raw := range comments {
			var c struct {
				Body string `json:"body"`
			}
			if json.Unmarshal(raw, &c) == nil && c.Body == body {
				return nil, errAlreadyMarked
			}
		}
		return []state.Note{{Author: author, Body: body}}, nil
	})
	if errors.Is(err, errAlreadyMarked) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("marking %s done: %w", taskID, err)
	}
	return true, nil
}
