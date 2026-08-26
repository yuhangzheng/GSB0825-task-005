// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package webhook

import (
	"context"
	"fmt"
	"strings"

	webhook_model "gitea.dev/models/webhook"
	api "gitea.dev/modules/structs"
)

// maskedRequestHeaders are returned masked, case-insensitively, so secrets never leak through the API.
var maskedRequestHeaders = []string{"authorization", "cookie"}

// deliveryStatus derives the public delivery status from the stored delivery flags.
func deliveryStatus(t *webhook_model.HookTask) string {
	switch {
	case !t.IsDelivered:
		return "pending"
	case t.IsSucceed:
		return "success"
	default:
		return "failure"
	}
}

func maskHeaders(headers map[string]string) map[string]string {
	if headers == nil {
		return nil
	}
	masked := make(map[string]string, len(headers))
	for k, v := range headers {
		if isMaskedHeader(k) {
			masked[k] = "[REDACTED]"
		} else {
			masked[k] = v
		}
	}
	return masked
}

func isMaskedHeader(name string) bool {
	for _, h := range maskedRequestHeaders {
		if strings.EqualFold(name, h) {
			return true
		}
	}
	return false
}

// ToHookDelivery converts a stored hook task to its API representation. It never
// mutates the source record: request headers are masked on a copy.
func ToHookDelivery(t *webhook_model.HookTask) *api.HookDelivery {
	d := &api.HookDelivery{
		ID:             t.ID,
		HookID:         t.HookID,
		UUID:           t.UUID,
		Event:          string(t.EventType),
		Status:         deliveryStatus(t),
		Delivered:      t.Delivered.AsTime(),
		ReplayOfID:     t.ReplayOfID,
		ReplayByUserID: t.ReplayByUserID,
	}
	if t.RequestInfo != nil {
		d.Request = &api.HookDeliveryRequest{
			URL:        t.RequestInfo.URL,
			HTTPMethod: t.RequestInfo.HTTPMethod,
			Headers:    maskHeaders(t.RequestInfo.Headers),
			Body:       t.RequestInfo.Body,
		}
	}
	if t.ResponseInfo != nil {
		d.Response = &api.HookDeliveryResponse{
			Status:  t.ResponseInfo.Status,
			Headers: t.ResponseInfo.Headers,
			Body:    t.ResponseInfo.Body,
		}
	}
	return d
}

// ListHookDeliveries returns the filtered deliveries of a hook and the total count
// matching the filter. An invalid status yields an error the router maps to 422.
func ListHookDeliveries(ctx context.Context, opts webhook_model.ListHookTaskOptions) ([]*api.HookDelivery, int64, error) {
	tasks, count, err := webhook_model.ListHookTasks(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	deliveries := make([]*api.HookDelivery, len(tasks))
	for i, t := range tasks {
		deliveries[i] = ToHookDelivery(t)
	}
	return deliveries, count, nil
}

// GetHookDelivery returns a single delivery that belongs to the given hook.
func GetHookDelivery(ctx context.Context, hookID, id int64) (*api.HookDelivery, error) {
	task, err := webhook_model.GetHookTaskByHookIDAndID(ctx, hookID, id)
	if err != nil {
		return nil, err
	}
	return ToHookDelivery(task), nil
}

// ReplayHookDelivery replays a completed delivery of the given hook by creating and
// enqueuing a new task, recording the source delivery and the triggering user.
func ReplayHookDelivery(ctx context.Context, hookID, id, doerID int64) (*api.HookDelivery, error) {
	task, err := webhook_model.ReplayHookTaskByID(ctx, hookID, id, doerID)
	if err != nil {
		return nil, err
	}
	if err := enqueueHookTask(task.ID); err != nil {
		return nil, fmt.Errorf("enqueueHookTask: %w", err)
	}
	return ToHookDelivery(task), nil
}
