package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// MergedMarker is what MarkMerged needs of the database.
type MergedMarker interface {
	TransitionWith(ctx context.Context, id string, to model.Status, build func(model.Status, []json.RawMessage) ([]state.Note, error)) error
}

var errAlreadyMarked = errors.New("the task already carries the merge")

// MarkMerged moves a task whose PR was merged to done, with the note that
// says so, once: it reports false, writing nothing, when the task is done and
// already carries it. One reopened since is finished again, without a second
// note. Accept and the run's poller both go through it, so when both
// see one merge only one records its event.
func MarkMerged(ctx context.Context, b MergedMarker, taskID, prURL, author string) (bool, error) {
	body := "PR merged: " + prURL
	err := b.TransitionWith(ctx, taskID, model.StatusDone, func(from model.Status, comments []json.RawMessage) ([]state.Note, error) {
		switch {
		case !MergeNoted(comments, prURL):
			return []state.Note{{Author: author, Body: body}}, nil
		case from == model.StatusDone:
			return nil, errAlreadyMarked
		}
		return nil, nil
	})
	if errors.Is(err, errAlreadyMarked) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("marking %s done: %w", taskID, err)
	}
	return true, nil
}

// MergeNoted reports that a task's comments already say prURL was merged.
func MergeNoted(comments []json.RawMessage, prURL string) bool {
	return slices.ContainsFunc(comments, func(raw json.RawMessage) bool {
		var c struct {
			Body string `json:"body"`
		}
		return json.Unmarshal(raw, &c) == nil && c.Body == "PR merged: "+prURL
	})
}
