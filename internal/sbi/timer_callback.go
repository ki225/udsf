package sbi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ki225/udsf/internal/context"
)

func NewTimerNotifier(log *slog.Logger) func(context.Timer) {
	client := newCallbackClient()
	return func(timer context.Timer) {
		if err := sendTimerNotification(client, timer); err != nil {
			log.Warn("timer expiry notification failed", "error", err)
		}
	}
}

func sendTimerNotification(client *http.Client, timer context.Timer) error {
	target := timer.CallbackReference
	timer.CallbackReference = ""
	payload, err := json.Marshal(timer)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return errors.New("could not construct timer callback request")
	}
	request.Header.Set("Content-Type", "application/json")
	return deliverCallback(client, request)
}
