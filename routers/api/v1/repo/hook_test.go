// Copyright 2018 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repo

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	"gitea.dev/models/webhook"
	"gitea.dev/modules/json"
	api "gitea.dev/modules/structs"
	webhook_module "gitea.dev/modules/webhook"
	"gitea.dev/services/context"
	"gitea.dev/services/contexttest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTestHook(t *testing.T) {
	unittest.PrepareTestEnv(t)

	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/test_hook",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	assert.NoError(t, db.Insert(t.Context(), hook))

	ctx, _ := contexttest.MockAPIContext(t, "user2/repo1/wiki/_pages")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadRepoCommit(t, ctx)
	contexttest.LoadUser(t, ctx, 2)
	TestHook(ctx)
	assert.Equal(t, http.StatusNoContent, ctx.Resp.WrittenStatus())

	unittest.AssertExistsAndLoadBean(t, &webhook.HookTask{
		HookID: hook.ID,
	}, unittest.Cond("is_delivered=?", false))
}

func insertHookDeliveryTasks(t *testing.T, hook *webhook.Webhook) (successTask, failureTask, pendingTask *webhook.HookTask) {
	t.Helper()
	var err error
	successTask, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hook.ID, PayloadContent: `{"ref":"main"}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true,
	})
	require.NoError(t, err)
	failureTask, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hook.ID, PayloadContent: `{"ref":"dev"}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventPush, IsDelivered: true,
	})
	require.NoError(t, err)
	pendingTask, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hook.ID, PayloadContent: `{"number":1}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventIssues,
	})
	require.NoError(t, err)
	return successTask, failureTask, pendingTask
}

func TestListHookDeliveries(t *testing.T) {
	unittest.PrepareTestEnv(t)

	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/list_deliveries",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook))
	insertHookDeliveryTasks(t, hook)

	call := func(query string) (*httptest.ResponseRecorder, []*api.HookDelivery) {
		ctx, resp := contexttest.MockAPIContext(t, "/user2/repo1?"+query)
		ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
		contexttest.LoadUser(t, ctx, 2)
		contexttest.LoadRepo(t, ctx, 1)
		ListHookDeliveries(ctx)
		return resp, decodeDeliveries(t, resp)
	}

	t.Run("StatusAndEventCombined", func(t *testing.T) {
		resp, deliveries := call("status=failure&event=push")
		assert.Equal(t, "1", resp.Header().Get("X-Total-Count"))
		require.Len(t, deliveries, 1)
		assert.Equal(t, "failure", deliveries[0].Status)
		assert.Equal(t, "push", deliveries[0].Event)
	})

	t.Run("StatusOnly", func(t *testing.T) {
		resp, deliveries := call("status=pending")
		assert.Equal(t, "1", resp.Header().Get("X-Total-Count"))
		require.Len(t, deliveries, 1)
		assert.Equal(t, "issues", deliveries[0].Event)
	})

	t.Run("EventOnly", func(t *testing.T) {
		resp, deliveries := call("event=push")
		assert.Equal(t, "2", resp.Header().Get("X-Total-Count"))
		assert.Len(t, deliveries, 2)
	})

	t.Run("PaginationUsesFilteredCount", func(t *testing.T) {
		resp, deliveries := call("page=1&limit=2")
		assert.Equal(t, "3", resp.Header().Get("X-Total-Count"))
		assert.Len(t, deliveries, 2)
		link := resp.Header().Get("Link")
		assert.Contains(t, link, `rel="next"`)
		assert.Contains(t, link, "page=2")
	})

	t.Run("InvalidStatus", func(t *testing.T) {
		ctx, _ := contexttest.MockAPIContext(t, "/user2/repo1?status=bogus")
		ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
		contexttest.LoadUser(t, ctx, 2)
		contexttest.LoadRepo(t, ctx, 1)
		ListHookDeliveries(ctx)
		assert.Equal(t, http.StatusUnprocessableEntity, ctx.Resp.WrittenStatus())
	})

	t.Run("HookOfAnotherRepoIsNotFound", func(t *testing.T) {
		ctx, _ := contexttest.MockAPIContext(t, "/user2/repo2")
		ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
		contexttest.LoadUser(t, ctx, 2)
		contexttest.LoadRepo(t, ctx, 2)
		ListHookDeliveries(ctx)
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
	})
}

func decodeDeliveries(t *testing.T, resp *httptest.ResponseRecorder) []*api.HookDelivery {
	t.Helper()
	require.Equal(t, http.StatusOK, resp.Code)
	var deliveries []*api.HookDelivery
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deliveries))
	return deliveries
}

func TestGetHookDelivery(t *testing.T) {
	unittest.PrepareTestEnv(t)

	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/get_delivery",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	otherHook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/get_delivery_other",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook, otherHook))
	successTask, _, _ := insertHookDeliveryTasks(t, hook)

	call := func(hookID, deliveryID int64) (*context.APIContext, *httptest.ResponseRecorder) {
		ctx, resp := contexttest.MockAPIContext(t, "/user2/repo1")
		ctx.SetPathParam("id", strconv.FormatInt(hookID, 10))
		ctx.SetPathParam("delivery_id", strconv.FormatInt(deliveryID, 10))
		contexttest.LoadUser(t, ctx, 2)
		contexttest.LoadRepo(t, ctx, 1)
		GetHookDelivery(ctx)
		return ctx, resp
	}

	t.Run("OK", func(t *testing.T) {
		ctx, resp := call(hook.ID, successTask.ID)
		assert.Equal(t, http.StatusOK, ctx.Resp.WrittenStatus())
		var delivery api.HookDelivery
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &delivery))
		assert.Equal(t, successTask.ID, delivery.ID)
		assert.Equal(t, hook.ID, delivery.HookID)
		assert.Equal(t, "success", delivery.Status)
		assert.Equal(t, "push", delivery.Event)
		assert.Zero(t, delivery.ReplayOfID)
	})

	t.Run("DeliveryOfAnotherHookIsNotFound", func(t *testing.T) {
		ctx, _ := call(otherHook.ID, successTask.ID)
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
	})

	t.Run("NonexistentDeliveryIsNotFound", func(t *testing.T) {
		ctx, _ := call(hook.ID, unittest.NonexistentID)
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
	})
}

func TestReplayHookDelivery(t *testing.T) {
	unittest.PrepareTestEnv(t)

	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/replay_delivery",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	otherHook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/replay_delivery_other",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook, otherHook))
	successTask, _, pendingTask := insertHookDeliveryTasks(t, hook)

	call := func(hookID, deliveryID int64) (*context.APIContext, *httptest.ResponseRecorder) {
		ctx, resp := contexttest.MockAPIContext(t, "POST /user2/repo1")
		ctx.SetPathParam("id", strconv.FormatInt(hookID, 10))
		ctx.SetPathParam("delivery_id", strconv.FormatInt(deliveryID, 10))
		contexttest.LoadUser(t, ctx, 2)
		contexttest.LoadRepo(t, ctx, 1)
		ReplayHookDelivery(ctx)
		return ctx, resp
	}

	t.Run("Accepted", func(t *testing.T) {
		taskCount := unittest.GetCount(t, &webhook.HookTask{HookID: hook.ID})
		ctx, resp := call(hook.ID, successTask.ID)
		assert.Equal(t, http.StatusAccepted, ctx.Resp.WrittenStatus())

		var delivery api.HookDelivery
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &delivery))
		assert.Equal(t, "pending", delivery.Status)
		assert.Equal(t, "push", delivery.Event)
		assert.Equal(t, successTask.ID, delivery.ReplayOfID)
		assert.EqualValues(t, 2, delivery.ReplayByUserID)
		assert.NotEqual(t, successTask.UUID, delivery.UUID)

		replay := unittest.AssertExistsAndLoadBean(t, &webhook.HookTask{ID: delivery.ID})
		assert.Equal(t, successTask.PayloadContent, replay.PayloadContent)
		assert.Equal(t, successTask.PayloadVersion, replay.PayloadVersion)
		assert.Equal(t, unittest.GetCount(t, &webhook.HookTask{HookID: hook.ID}), taskCount+1)

		// source delivery is untouched
		source := unittest.AssertExistsAndLoadBean(t, &webhook.HookTask{ID: successTask.ID})
		assert.Zero(t, source.ReplayOfID)
		assert.True(t, source.IsSucceed)
	})

	t.Run("NotFoundCasesCreateNoTask", func(t *testing.T) {
		taskCount := unittest.GetCount(t, &webhook.HookTask{})
		ctx, _ := call(otherHook.ID, successTask.ID) // delivery of another hook
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
		ctx, _ = call(hook.ID, pendingTask.ID) // undelivered source
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
		ctx, _ = call(hook.ID, unittest.NonexistentID)
		assert.Equal(t, http.StatusNotFound, ctx.Resp.WrittenStatus())
		assert.Equal(t, taskCount, unittest.GetCount(t, &webhook.HookTask{}))
	})
}
