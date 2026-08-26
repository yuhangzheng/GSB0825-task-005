// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package webhook

import (
	"context"

	webhook_model "gitea.dev/models/webhook"
	api "gitea.dev/modules/structs"
	"gitea.dev/modules/util"
)

// redactedHeader replaces sensitive header values in API responses.
const redactedHeader = "[REDACTED]"

// maskSensitiveHeaders returns a copy of the headers with Authorization and
// Cookie values masked case-insensitively. The stored headers are never
// modified, so masking happens on conversion instead of in the database.
func maskSensitiveHeaders(headers map[string]string) map[string]string {
	masked := make(map[string]string, len(headers))
	for k, v := range headers {
		if util.AsciiEqualFold(k, "Authorization") || util.AsciiEqualFold(k, "Cookie") {
			v = redactedHeader
		}
		masked[k] = v
	}
	return masked
}

// ToHookDelivery converts a models.HookTask to its API representation.
func ToHookDelivery(t *webhook_model.HookTask) *api.HookTask {
	status := webhook_model.HookTaskStatusPending
	if t.IsDelivered {
		if t.IsSucceed {
			status = webhook_model.HookTaskStatusSuccess
		} else {
			status = webhook_model.HookTaskStatusFailure
		}
	}

	apiTask := &api.HookTask{
		ID:             t.ID,
		UUID:           t.UUID,
		Event:          string(t.EventType),
		Status:         status,
		Delivered:      t.Delivered.AsTime(),
		PayloadVersion: t.PayloadVersion,
		ReplayOfID:     t.ReplayOfID,
		ReplayByUserID: t.ReplayByUserID,
	}
	if t.RequestInfo != nil {
		apiTask.Request = &api.HookTaskRequest{
			URL:        t.RequestInfo.URL,
			HTTPMethod: t.RequestInfo.HTTPMethod,
			Headers:    maskSensitiveHeaders(t.RequestInfo.Headers),
			Body:       t.RequestInfo.Body,
		}
	}
	if t.ResponseInfo != nil {
		apiTask.Response = &api.HookTaskResponse{
			StatusCode: t.ResponseInfo.Status,
			Headers:    maskSensitiveHeaders(t.ResponseInfo.Headers),
			Body:       t.ResponseInfo.Body,
		}
	}
	return apiTask
}

// ListHookTasks lists the deliveries of a hook as API objects and returns the
// total number of deliveries matching the filters (ignoring pagination).
func ListHookTasks(ctx context.Context, opts webhook_model.ListHookTaskOptions) ([]*api.HookTask, int64, error) {
	tasks, count, err := webhook_model.ListHookTasks(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	apiTasks := make([]*api.HookTask, len(tasks))
	for i := range tasks {
		apiTasks[i] = ToHookDelivery(tasks[i])
	}
	return apiTasks, count, nil
}

// GetHookDelivery returns the delivery with the given ID belonging to the given hook
// as an API object. ErrHookTaskNotExist is returned for foreign or missing tasks.
func GetHookDelivery(ctx context.Context, hookID, taskID int64) (*api.HookTask, error) {
	task, err := webhook_model.GetHookTaskByHookID(ctx, hookID, taskID)
	if err != nil {
		return nil, err
	}
	return ToHookDelivery(task), nil
}

// ReplayHookTaskByID creates a new pending delivery replaying the given source
// delivery of the hook and enqueues it for delivery. The source delivery must
// belong to the hook and be already delivered, otherwise ErrHookTaskNotExist is
// returned and no task is created. The source record is never modified.
func ReplayHookTaskByID(ctx context.Context, w *webhook_model.Webhook, taskID, doerID int64) (*api.HookTask, error) {
	task, err := webhook_model.ReplayHookTaskByID(ctx, w.ID, taskID, doerID)
	if err != nil {
		return nil, err
	}
	if err := enqueueHookTask(task.ID); err != nil {
		return nil, err
	}
	return ToHookDelivery(task), nil
}
