// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repo

import (
	"net/http"
	"strconv"
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	"gitea.dev/models/webhook"
	"gitea.dev/modules/json"
	api "gitea.dev/modules/structs"
	webhook_module "gitea.dev/modules/webhook"
	"gitea.dev/services/contexttest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newDeliveryHook(t *testing.T) *webhook.Webhook {
	hook := &webhook.Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/delivery_hook",
		ContentType: webhook.ContentTypeJSON,
		Events:      `{"push_only":true}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook))
	return hook
}

func seedDeliveries(t *testing.T, hookID int64) (success, failure, pending *webhook.HookTask) {
	var err error
	success, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hookID, PayloadVersion: 2, EventType: webhook_module.HookEventPush,
		IsDelivered: true, IsSucceed: true, PayloadContent: `{"ref":"main"}`,
	})
	require.NoError(t, err)
	failure, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hookID, PayloadVersion: 2, EventType: webhook_module.HookEventPush,
		IsDelivered: true, IsSucceed: false, PayloadContent: `{"ref":"main"}`,
	})
	require.NoError(t, err)
	pending, err = webhook.CreateHookTask(t.Context(), &webhook.HookTask{
		HookID: hookID, PayloadVersion: 2, EventType: webhook_module.HookEventIssues,
		PayloadContent: `{}`,
	})
	require.NoError(t, err)
	return success, failure, pending
}

func TestListHookDeliveriesFilterAndCount(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook := newDeliveryHook(t)
	seedDeliveries(t, hook.ID)

	ctx, resp := contexttest.MockAPIContext(t, "user2/repo1?status=success&event=push")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	ListHookDeliveries(ctx)

	assert.Equal(t, http.StatusOK, resp.Code)
	assert.Equal(t, "1", resp.Header().Get("X-Total-Count"))
	var deliveries []*api.HookDelivery
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deliveries))
	require.Len(t, deliveries, 1)
	assert.Equal(t, "success", deliveries[0].Status)
}

func TestListHookDeliveriesInvalidStatus(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook := newDeliveryHook(t)

	ctx, resp := contexttest.MockAPIContext(t, "user2/repo1?status=bogus")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	ListHookDeliveries(ctx)

	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code)
}

func TestGetHookDeliveryScoped(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook := newDeliveryHook(t)
	success, _, _ := seedDeliveries(t, hook.ID)

	ctx, resp := contexttest.MockAPIContext(t, "user2/repo1")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	ctx.SetPathParam("delivery_id", strconv.FormatInt(success.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	GetHookDelivery(ctx)
	assert.Equal(t, http.StatusOK, resp.Code)

	// A delivery of another hook must not be reachable through this hook.
	other := newDeliveryHook(t)
	ctx, resp = contexttest.MockAPIContext(t, "user2/repo1")
	ctx.SetPathParam("id", strconv.FormatInt(other.ID, 10))
	ctx.SetPathParam("delivery_id", strconv.FormatInt(success.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	GetHookDelivery(ctx)
	assert.Equal(t, http.StatusNotFound, resp.Code)
}

func TestReplayHookDelivery(t *testing.T) {
	unittest.PrepareTestEnv(t)
	hook := newDeliveryHook(t)
	success, _, pending := seedDeliveries(t, hook.ID)

	ctx, resp := contexttest.MockAPIContext(t, "user2/repo1")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	ctx.SetPathParam("delivery_id", strconv.FormatInt(success.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	ReplayHookDelivery(ctx)

	require.Equal(t, http.StatusAccepted, resp.Code)
	var replay api.HookDelivery
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &replay))
	assert.Equal(t, success.ID, replay.ReplayOfID)
	assert.EqualValues(t, 2, replay.ReplayByUserID)
	assert.Equal(t, "pending", replay.Status)

	replayed := unittest.AssertExistsAndLoadBean(t, &webhook.HookTask{ID: replay.ID})
	assert.Equal(t, success.PayloadContent, replayed.PayloadContent)
	assert.False(t, replayed.IsDelivered)

	// A not-yet-delivered source cannot be replayed and creates no task.
	before := unittest.GetCount(t, &webhook.HookTask{HookID: hook.ID})
	ctx, resp = contexttest.MockAPIContext(t, "user2/repo1")
	ctx.SetPathParam("id", strconv.FormatInt(hook.ID, 10))
	ctx.SetPathParam("delivery_id", strconv.FormatInt(pending.ID, 10))
	contexttest.LoadRepo(t, ctx, 1)
	contexttest.LoadUser(t, ctx, 2)
	ReplayHookDelivery(ctx)
	assert.Equal(t, http.StatusNotFound, resp.Code)
	assert.Equal(t, before, unittest.GetCount(t, &webhook.HookTask{HookID: hook.ID}))
}
