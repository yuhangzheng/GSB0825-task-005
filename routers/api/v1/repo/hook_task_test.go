// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	"gitea.dev/models/webhook"
	api "gitea.dev/modules/structs"
	webhook_module "gitea.dev/modules/webhook"
	"gitea.dev/services/context"
	"gitea.dev/services/contexttest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func prepareHookDeliveries(t *testing.T) (*webhook.Webhook, []*webhook.HookTask) {
	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/delivery_hook",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook))

	tasks := make([]*webhook.HookTask, 0, 3)
	for _, task := range []*webhook.HookTask{
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: false},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventIssues},
	} {
		created, err := webhook.CreateHookTask(t.Context(), task)
		require.NoError(t, err)
		tasks = append(tasks, created)
	}
	return hook, tasks
}

func TestListHookDeliveries(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook, _ := prepareHookDeliveries(t)

	listPath := func(query string) string {
		return fmt.Sprintf("user2/repo1/hooks/%d/deliveries?%s", hook.ID, query)
	}
	callList := func(query string) (*context.APIContext, *httptest.ResponseRecorder) {
		ctx, resp := contexttest.MockAPIContext(t, listPath(query))
		ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
		contexttest.LoadRepo(t, ctx, 1)
		ListHookDeliveries(ctx)
		return ctx, resp
	}

	// status + event combined filter: only the successful push delivery matches
	_, resp := callList("status=success&event=push")
	require.Equal(t, http.StatusOK, resp.Code)
	var deliveries []api.HookTask
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deliveries))
	require.Len(t, deliveries, 1)
	assert.Equal(t, webhook.HookTaskStatusSuccess, deliveries[0].Status)
	assert.Equal(t, string(webhook_module.HookEventPush), deliveries[0].Event)
	assert.Equal(t, "1", resp.Header().Get("X-Total-Count"))

	// status and event filters map to the expected delivery states and counts
	for _, tc := range []struct {
		query  string
		status string
		count  int
	}{
		{"status=failure", webhook.HookTaskStatusFailure, 1},
		{"status=pending", webhook.HookTaskStatusPending, 1},
		{"event=issues", "", 1},
		{"status=success&event=issues", "", 0},
		{"", "", 3},
	} {
		_, resp := callList(tc.query)
		require.Equal(t, http.StatusOK, resp.Code, tc.query)
		var got []api.HookTask
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &got))
		assert.Len(t, got, tc.count, tc.query)
		if tc.status != "" && tc.count > 0 {
			assert.Equal(t, tc.status, got[0].Status, tc.query)
		}
		assert.Equal(t, strconv.Itoa(tc.count), resp.Header().Get("X-Total-Count"), tc.query)
	}

	// invalid status is a 422 before any filtering
	_, resp = callList("status=bogus")
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code)

	// total count and Link header are based on the filtered, unpaged result set
	_, resp = callList("limit=2")
	require.Equal(t, http.StatusOK, resp.Code)
	var page []api.HookTask
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &page))
	assert.Len(t, page, 2)
	assert.Equal(t, "3", resp.Header().Get("X-Total-Count"))
	assert.Contains(t, resp.Header().Get("Link"), `rel="next"`)
	assert.Contains(t, resp.Header().Get("Link"), "limit=2")

	// a hook owned by another repository is 404
	ctx, resp := contexttest.MockAPIContext(t, listPath(""))
	ctx.SetPathParam("id", "99999999")
	contexttest.LoadRepo(t, ctx, 1)
	ListHookDeliveries(ctx)
	assert.Equal(t, http.StatusNotFound, resp.Code)
}

func TestGetHookDelivery(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook, tasks := prepareHookDeliveries(t)

	otherHook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/delivery_hook_other",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), otherHook))
	otherTask, err := webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: otherHook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush,
	})
	require.NoError(t, err)

	callGet := func(hookID, deliveryID int64) int {
		ctx, resp := contexttest.MockAPIContext(t, fmt.Sprintf("user2/repo1/hooks/%d/deliveries/%d", hookID, deliveryID))
		ctx.SetPathParam("id", strconv.FormatInt(hookID, 10))
		ctx.SetPathParam("delivery_id", strconv.FormatInt(deliveryID, 10))
		contexttest.LoadRepo(t, ctx, 1)
		GetHookDelivery(ctx)
		return resp.Code
	}

	require.Equal(t, http.StatusOK, callGet(hook.ID, tasks[0].ID))

	ctx, resp := contexttest.MockAPIContext(t, fmt.Sprintf("user2/repo1/hooks/%d/deliveries/%d", hook.ID, tasks[0].ID))
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	ctx.SetPathParam("delivery_id", strconv.FormatInt(tasks[0].ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	GetHookDelivery(ctx)
	require.Equal(t, http.StatusOK, resp.Code)
	var delivery api.HookTask
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &delivery))
	assert.Equal(t, tasks[0].ID, delivery.ID)
	assert.Equal(t, webhook.HookTaskStatusSuccess, delivery.Status)

	// delivery belongs to a different hook
	assert.Equal(t, http.StatusNotFound, callGet(hook.ID, otherTask.ID))
	// delivery does not exist
	assert.Equal(t, http.StatusNotFound, callGet(hook.ID, 99999999))
	// hook does not exist in this repository
	assert.Equal(t, http.StatusNotFound, callGet(99999999, tasks[0].ID))
}

func TestReplayHookDelivery(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook, tasks := prepareHookDeliveries(t)

	otherHook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/delivery_hook_replay_other",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), otherHook))

	callReplay := func(hookID, deliveryID int64) (int, *httptest.ResponseRecorder) {
		ctx, resp := contexttest.MockAPIContext(t, fmt.Sprintf("POST user2/repo1/hooks/%d/deliveries/%d/attempts", hookID, deliveryID))
		ctx.SetPathParam("id", strconv.FormatInt(hookID, 10))
		ctx.SetPathParam("delivery_id", strconv.FormatInt(deliveryID, 10))
		contexttest.LoadRepo(t, ctx, 1)
		contexttest.LoadUser(t, ctx, 2)
		ReplayHookDelivery(ctx)
		return resp.Code, resp
	}

	// a completed delivery is replayed into a new pending, audited task
	code, resp := callReplay(hook.ID, tasks[0].ID)
	require.Equal(t, http.StatusAccepted, code)
	var replayed api.HookTask
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &replayed))
	assert.Equal(t, webhook.HookTaskStatusPending, replayed.Status)
	assert.Equal(t, tasks[0].ID, replayed.ReplayOfID)
	assert.EqualValues(t, 2, replayed.ReplayByUserID)
	assert.NotEqual(t, tasks[0].UUID, replayed.UUID)

	// the new delivery is persisted with audit fields and copied payload
	newTask := unittest.AssertExistsAndLoadBean(t, &webhook.HookTask{
		HookID:     hook.ID,
		ReplayOfID: tasks[0].ID,
	})
	assert.EqualValues(t, 2, newTask.ReplayByUserID)
	assert.Equal(t, tasks[0].PayloadContent, newTask.PayloadContent)
	assert.Equal(t, tasks[0].EventType, newTask.EventType)
	assert.Equal(t, tasks[0].PayloadVersion, newTask.PayloadVersion)

	// pending (undelivered) deliveries cannot be replayed
	code, _ = callReplay(hook.ID, tasks[2].ID)
	assert.Equal(t, http.StatusNotFound, code)

	// a delivery of another hook cannot be replayed through this hook
	code, _ = callReplay(otherHook.ID, tasks[0].ID)
	assert.Equal(t, http.StatusNotFound, code)
	otherCount, err := db.Count[webhook.HookTask](t.Context(), webhook.ListHookTaskOptions{
		ListOptions: db.ListOptionsAll,
		HookID:      otherHook.ID,
	})
	require.NoError(t, err)
	assert.EqualValues(t, 0, otherCount)

	// a nonexistent delivery cannot be replayed
	code, _ = callReplay(hook.ID, 99999999)
	assert.Equal(t, http.StatusNotFound, code)

	// the source record is unchanged
	source, err := webhook.GetHookTaskByID(t.Context(), tasks[0].ID)
	require.NoError(t, err)
	assert.True(t, source.IsDelivered)
	assert.True(t, source.IsSucceed)
	assert.Zero(t, source.ReplayOfID)
}
