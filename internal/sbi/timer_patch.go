package sbi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/gin-gonic/gin"
	"github.com/ki225/udsf/internal/context"
)

type timerPatch struct {
	Op    string          `json:"op"`
	Path  *string         `json:"path"`
	From  *string         `json:"from,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

type timerPatchFailure struct {
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

func (s *TimerService) patchTimer(c *gin.Context) {
	scope, id, _, ok := timerRequest(c, false)
	if !ok {
		return
	}
	body, ok := timerBody(c, "application/json-patch+json")
	if !ok {
		return
	}
	operations, err := parseTimerPatch(body)
	if err != nil {
		problem(c, http.StatusBadRequest, "INVALID_MSG_FORMAT", err.Error())
		return
	}
	var report []timerPatchFailure
	err = s.processor.Update(scope, id, func(timer context.Timer) (context.Timer, bool) {
		updated, failures := s.applyTimerPatch(timer, operations)
		report = failures
		return updated, len(failures) < len(operations)
	})
	if err != nil {
		timerProblem(c, err)
		return
	}
	if len(report) != 0 {
		c.JSON(http.StatusOK, struct {
			Report []timerPatchFailure `json:"report"`
		}{Report: report})
		return
	}
	c.Status(http.StatusNoContent)
}

func parseTimerPatch(data []byte) ([]timerPatch, error) {
	var operations []timerPatch
	if err := json.Unmarshal(data, &operations); err != nil || len(operations) == 0 {
		return nil, errors.New("PATCH requires a nonempty array of PatchItem objects")
	}
	for _, op := range operations {
		if op.Path == nil || !validJSONPointer(*op.Path) {
			return nil, errors.New("PatchItem requires a valid path")
		}
		switch op.Op {
		case "add", "replace", "test":
			if len(op.Value) == 0 {
				return nil, errors.New("PatchItem requires a value")
			}
		case "copy", "move":
			if op.From == nil || !validJSONPointer(*op.From) {
				return nil, errors.New("PatchItem requires a valid from pointer")
			}
		case "remove":
		default:
			return nil, fmt.Errorf("invalid PatchItem op %q", op.Op)
		}
	}
	return operations, nil
}

func validJSONPointer(pointer string) bool {
	if pointer != "" && !strings.HasPrefix(pointer, "/") {
		return false
	}
	for index := 0; index < len(pointer); index++ {
		if pointer[index] != '~' {
			continue
		}
		index++
		if index == len(pointer) || (pointer[index] != '0' && pointer[index] != '1') {
			return false
		}
	}
	return true
}

func (s *TimerService) applyTimerPatch(timer context.Timer, operations []timerPatch) (context.Timer, []timerPatchFailure) {
	current, _ := json.Marshal(timer)
	var report []timerPatchFailure
	options := jsonpatch.NewApplyOptions()
	options.SupportNegativeIndices = false
	options.AccumulatedCopySizeLimit = maxTimerBody
	for _, op := range operations {
		updated, data, err := s.applyTimerOperation(current, op, options)
		if err != nil {
			report = append(report, timerPatchFailure{Path: *op.Path, Reason: err.Error()})
			continue
		}
		timer, current = updated, data
	}
	return timer, report
}

func (s *TimerService) applyTimerOperation(current []byte, op timerPatch, options *jsonpatch.ApplyOptions) (context.Timer, []byte, error) {
	encoded, err := json.Marshal([]timerPatch{op})
	if err != nil {
		return context.Timer{}, nil, err
	}
	patch, err := jsonpatch.DecodePatch(encoded)
	if err != nil {
		return context.Timer{}, nil, err
	}
	data, err := patch.ApplyWithOptions(current, options)
	if err != nil {
		return context.Timer{}, nil, err
	}
	if len(data) > maxTimerBody {
		return context.Timer{}, nil, errors.New("patched Timer exceeds 1 MiB")
	}
	timer, err := s.decodeTimer(data)
	return timer, data, err
}
