// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package webhook

import (
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	webhook_model "gitea.dev/models/webhook"
	webhook_module "gitea.dev/modules/webhook"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToHookTaskStatusAndMasking(t *testing.T) {
	task := &webhook_model.HookTask{
		ID:             7,
		UUID:           "uuid-7",
		EventType:      webhook_module.HookEventPush,
		PayloadVersion: 2,
		IsDelivered:    true,
		IsSucceed:      false,
		RequestInfo: &webhook_model.HookRequest{
			URL:        "https://example.com/hook",
			HTTPMethod: "POST",
			Headers: map[string]string{
				"Authorization": "Bearer secret",
				"cookie":        "session=abc",
				"X-Custom":      "keep-me",
			},
			Body: `{"ref":"main"}`,
		},
		ResponseInfo: &webhook_model.HookResponse{
			Status: 500,
			Headers: map[string]string{
				"Set-Cookie":   "x=1",
				"Content-Type": "application/json",
			},
			Body: "nope",
		},
	}

	apiTask := ToHookDelivery(task)
	assert.Equal(t, webhook_model.HookTaskStatusFailure, apiTask.Status)
	assert.Equal(t, "push", apiTask.Event)
	assert.Equal(t, redactedHeader, apiTask.Request.Headers["Authorization"])
	assert.Equal(t, redactedHeader, apiTask.Request.Headers["cookie"])
	assert.Equal(t, "keep-me", apiTask.Request.Headers["X-Custom"])
	assert.Equal(t, "x=1", apiTask.Response.Headers["Set-Cookie"])

	// masking happens on conversion, the stored record must stay untouched
	assert.Equal(t, "Bearer secret", task.RequestInfo.Headers["Authorization"])
	assert.Equal(t, "session=abc", task.RequestInfo.Headers["cookie"])

	assert.Equal(t, webhook_model.HookTaskStatusPending, ToHookDelivery(&webhook_model.HookTask{
		EventType: webhook_module.HookEventIssues,
	}).Status)
	assert.Equal(t, webhook_model.HookTaskStatusSuccess, ToHookDelivery(&webhook_model.HookTask{
		IsDelivered: true,
		IsSucceed:   true,
	}).Status)
}

func TestServiceReplayHookTaskByID(t *testing.T) {
	unittest.PrepareTestEnv(t)

	hook := &webhook_model.Webhook{
		RepoID:      1,
		URL:         "http://localhost/gitea-webhook-test-replay",
		ContentType: webhook_model.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook))

	source, err := webhook_model.CreateHookTask(t.Context(), &webhook_model.HookTask{
		HookID:         hook.ID,
		PayloadContent: `{"ref":"main"}`,
		PayloadVersion: 2,
		EventType:      webhook_module.HookEventPush,
		IsDelivered:    true,
		IsSucceed:      true,
	})
	require.NoError(t, err)

	apiTask, err := ReplayHookTaskByID(t.Context(), hook, source.ID, 42)
	require.NoError(t, err)
	assert.Equal(t, webhook_model.HookTaskStatusPending, apiTask.Status)
	assert.Equal(t, source.ID, apiTask.ReplayOfID)
	assert.EqualValues(t, 42, apiTask.ReplayByUserID)
	assert.NotEqual(t, source.UUID, apiTask.UUID)

	// audit fields are persisted on the new delivery
	replay := unittest.AssertExistsAndLoadBean(t, &webhook_model.HookTask{
		HookID:     hook.ID,
		ReplayOfID: source.ID,
	})
	assert.EqualValues(t, 42, replay.ReplayByUserID)
	assert.Equal(t, source.PayloadContent, replay.PayloadContent)
	assert.Equal(t, source.EventType, replay.EventType)
	assert.Equal(t, source.PayloadVersion, replay.PayloadVersion)

	// pending (undelivered) tasks cannot be replayed
	pending, err := webhook_model.CreateHookTask(t.Context(), &webhook_model.HookTask{
		HookID:         hook.ID,
		PayloadVersion: 2,
		EventType:      webhook_module.HookEventPush,
	})
	require.NoError(t, err)
	_, err = ReplayHookTaskByID(t.Context(), hook, pending.ID, 42)
	assert.True(t, webhook_model.IsErrHookTaskNotExist(err))

	// tasks of another hook cannot be replayed through this hook
	otherHook := &webhook_model.Webhook{
		RepoID:      1,
		URL:         "http://localhost/gitea-webhook-test-replay-other",
		ContentType: webhook_model.ContentTypeJSON,
		Events:      `{"push_only":true}`,
	}
	require.NoError(t, db.Insert(t.Context(), otherHook))
	_, err = ReplayHookTaskByID(t.Context(), otherHook, source.ID, 42)
	assert.True(t, webhook_model.IsErrHookTaskNotExist(err))

	// the source record is never modified
	reloaded, err := webhook_model.GetHookTaskByID(t.Context(), source.ID)
	require.NoError(t, err)
	assert.True(t, reloaded.IsDelivered)
	assert.True(t, reloaded.IsSucceed)
	assert.Zero(t, reloaded.ReplayOfID)
	assert.Zero(t, reloaded.ReplayByUserID)
}
