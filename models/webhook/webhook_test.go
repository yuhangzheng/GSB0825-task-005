// Copyright 2017 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package webhook

import (
	"context"
	"testing"
	"time"
	"uuid"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	"gitea.dev/modules/json"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/timeutil"
	webhook_module "gitea.dev/modules/webhook"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/builder"
)

func prepareWebhookTestData() error {
	if err := unittest.PrepareTestDatabase(); err != nil {
		return err
	}
	var hooks []*Webhook
	hooks = append(hooks, &Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/url1",
		ContentType: ContentTypeJSON,
		Events:      `{"push_only":true,"send_everything":false,"choose_events":false,"events":{"create":false,"push":true,"pull_request":false}}`,
		IsActive:    true,
	})
	hooks = append(hooks, &Webhook{
		RepoID:      1,
		URL:         "https://www.example.com/url2",
		ContentType: ContentTypeJSON,
		Events:      `{}`,
		IsActive:    false,
	})
	hooks = append(hooks, &Webhook{
		OwnerID:     3,
		RepoID:      3,
		URL:         "https://www.example.com/url3",
		ContentType: ContentTypeJSON,
		Events:      `{"push_only":false,"send_everything":false,"choose_events":false,"events":{"create":false,"push":true,"pull_request":true}}`,
		IsActive:    true,
	})
	hooks = append(hooks, &Webhook{
		OwnerID:     3,
		RepoID:      3,
		URL:         "https://www.example.com/url3",
		ContentType: ContentTypeJSON,
		Events:      `{}`,
	})
	hooks = append(hooks, &Webhook{
		RepoID:      2,
		URL:         "https://www.example.com/url4",
		ContentType: ContentTypeJSON,
		Events:      `{"push_only":true,"branch_filter":"{master,feature*}"}`,
		IsActive:    true,
	})
	hooks = append(hooks, &Webhook{
		URL:             "https://www.example.com/system",
		ContentType:     ContentTypeJSON,
		Events:          `{"push_only":true,"branch_filter":"{master,feature*}"}`,
		IsSystemWebhook: true,
	})
	hooks = append(hooks, &Webhook{
		URL:         "https://www.example.com/default",
		ContentType: ContentTypeJSON,
		Events:      `{"push_only":true,"branch_filter":"{master,feature*}"}`,
	})
	ctx := context.Background()
	if err := db.TruncateBeans(ctx, &Webhook{}); err != nil {
		return err
	}
	if err := db.Insert(ctx, hooks); err != nil {
		return err
	}

	hook, _, _ := db.Get[Webhook](ctx, builder.Eq{"repo_id": 1, "is_active": true})
	var tasks []*HookTask
	tasks = append(tasks, &HookTask{HookID: hook.ID, UUID: uuid.New().String()})
	tasks = append(tasks, &HookTask{HookID: hook.ID, UUID: uuid.New().String()})
	tasks = append(tasks, &HookTask{HookID: hook.ID, UUID: uuid.New().String()})
	if err := db.TruncateBeans(ctx, &HookTask{}); err != nil {
		return err
	}
	return db.Insert(ctx, tasks)
}

func TestWebHookContentType(t *testing.T) {
	assert.Equal(t, "json", ContentTypeJSON.Name())
	assert.Equal(t, "form", ContentTypeForm.Name())
	assert.True(t, IsValidHookContentType("json"))
	assert.True(t, IsValidHookContentType("form"))
	assert.False(t, IsValidHookContentType("invalid"))
}

func TestWebhook_History(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	tasks, err := hook.History(t.Context(), 0)
	require.NoError(t, err)
	require.Len(t, tasks, 3)

	hook = unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, Events: "{}"})
	tasks, err = hook.History(t.Context(), 0)
	assert.NoError(t, err)
	assert.Empty(t, tasks)
}

func TestWebhook_UpdateEvent(t *testing.T) {
	webhook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	hookEvent := &webhook_module.HookEvent{
		PushOnly:       true,
		SendEverything: false,
		ChooseEvents:   false,
		HookEvents: webhook_module.HookEvents{
			webhook_module.HookEventCreate:      false,
			webhook_module.HookEventPush:        true,
			webhook_module.HookEventPullRequest: false,
		},
	}
	webhook.HookEvent = hookEvent
	assert.NoError(t, webhook.UpdateEvent())
	assert.NotEmpty(t, webhook.Events)
	actualHookEvent := &webhook_module.HookEvent{}
	assert.NoError(t, json.Unmarshal([]byte(webhook.Events), actualHookEvent))
	assert.Equal(t, *hookEvent, *actualHookEvent)
}

func TestWebhook_EventsArray(t *testing.T) {
	assert.Equal(t, []string{
		"create", "delete", "fork", "push",
		"issues", "issue_assign", "issue_label", "issue_milestone", "issue_comment",
		"pull_request", "pull_request_assign", "pull_request_label", "pull_request_milestone",
		"pull_request_comment", "pull_request_review_approved", "pull_request_review_rejected",
		"pull_request_review_comment", "pull_request_sync", "pull_request_review_request", "wiki", "repository", "release",
		"package", "status", "workflow_run", "workflow_job",
	},
		(&Webhook{
			HookEvent: &webhook_module.HookEvent{SendEverything: true},
		}).EventsArray(),
	)

	assert.Equal(t, []string{"push"},
		(&Webhook{
			HookEvent: &webhook_module.HookEvent{PushOnly: true},
		}).EventsArray(),
	)
}

func TestCreateWebhook(t *testing.T) {
	hook := &Webhook{
		RepoID:      3,
		URL:         "https://www.example.com/unit_test",
		ContentType: ContentTypeJSON,
		Events:      `{"push_only":false,"send_everything":false,"choose_events":false,"events":{"create":false,"push":true,"pull_request":true}}`,
	}
	unittest.AssertNotExistsBean(t, hook)
	assert.NoError(t, CreateWebhook(t.Context(), hook))
	unittest.AssertExistsAndLoadBean(t, hook)
}

func TestGetWebhookByRepoID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	loaded, err := GetWebhookByRepoID(t.Context(), 1, hook.ID)
	assert.NoError(t, err)
	assert.Equal(t, hook.ID, loaded.ID)

	_, err = GetWebhookByRepoID(t.Context(), unittest.NonexistentID, unittest.NonexistentID)
	assert.Error(t, err)
	assert.True(t, IsErrWebhookNotExist(err))
}

func TestGetWebhookByOwnerID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{OwnerID: 3})
	loaded, err := GetWebhookByOwnerID(t.Context(), 3, hook.ID)
	require.NoError(t, err)
	require.Equal(t, hook.ID, loaded.ID)

	_, err = GetWebhookByOwnerID(t.Context(), unittest.NonexistentID, unittest.NonexistentID)
	assert.Error(t, err)
	assert.True(t, IsErrWebhookNotExist(err))
}

func TestGetActiveWebhooksByRepoID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	hooks, err := db.Find[Webhook](t.Context(), ListWebhookOptions{RepoID: 1, IsActive: optional.Some(true)})
	require.NoError(t, err)
	require.Len(t, hooks, 1)
	assert.Equal(t, hook.ID, hooks[0].ID)
	assert.True(t, hooks[0].IsActive)
}

func TestGetWebhooksByRepoID(t *testing.T) {
	hooks, err := db.Find[Webhook](t.Context(), ListWebhookOptions{RepoID: 1})
	require.NoError(t, err)
	require.Len(t, hooks, 2)
	assert.Equal(t, int64(1), hooks[0].RepoID)
	assert.True(t, hooks[0].IsActive)
	assert.Equal(t, int64(1), hooks[1].RepoID)
	assert.False(t, hooks[1].IsActive)
}

func TestGetActiveWebhooksByOwnerID(t *testing.T) {
	hooks, err := db.Find[Webhook](t.Context(), ListWebhookOptions{OwnerID: 3, IsActive: optional.Some(true)})
	require.NoError(t, err)
	require.Len(t, hooks, 1)
	assert.Equal(t, int64(3), hooks[0].OwnerID)
	assert.True(t, hooks[0].IsActive)
}

func TestGetWebhooksByOwnerID(t *testing.T) {
	hooks, err := db.Find[Webhook](t.Context(), ListWebhookOptions{OwnerID: 3})
	require.NoError(t, err)
	require.Len(t, hooks, 2)
	assert.Equal(t, int64(3), hooks[0].OwnerID)
	assert.True(t, hooks[0].IsActive)
	assert.Equal(t, int64(3), hooks[1].OwnerID)
	assert.False(t, hooks[1].IsActive)
}

func TestUpdateWebhook(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, Events: `{}`})
	require.False(t, hook.IsActive)
	hook.IsActive = true
	hook.ContentType = ContentTypeForm
	unittest.AssertNotExistsBean(t, hook)
	assert.NoError(t, UpdateWebhook(t.Context(), hook))
	unittest.AssertExistsAndLoadBean(t, hook)
}

func TestDeleteWebhookByRepoID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, Events: `{}`})
	assert.NoError(t, DeleteWebhookByRepoID(t.Context(), 1, hook.ID))
	unittest.AssertNotExistsBean(t, &Webhook{ID: hook.ID, RepoID: 1})

	err := DeleteWebhookByRepoID(t.Context(), unittest.NonexistentID, unittest.NonexistentID)
	assert.True(t, IsErrWebhookNotExist(err))
}

func TestDeleteWebhookByOwnerID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{OwnerID: 3, Events: `{}`})
	assert.NoError(t, DeleteWebhookByOwnerID(t.Context(), 3, hook.ID))
	unittest.AssertNotExistsBean(t, &Webhook{ID: hook.ID, OwnerID: 3})

	err := DeleteWebhookByOwnerID(t.Context(), unittest.NonexistentID, unittest.NonexistentID)
	assert.True(t, IsErrWebhookNotExist(err))
}

func TestHookTasks(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	hookTasks, err := HookTasks(t.Context(), hook.ID, 1)
	assert.NoError(t, err)
	assert.Len(t, hookTasks, 3)
	hookTasks, err = HookTasks(t.Context(), unittest.NonexistentID, 1)
	assert.NoError(t, err)
	assert.Empty(t, hookTasks)
}

func TestListHookTasksFiltersAndCounts(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://example.com/audit", ContentType: ContentTypeJSON, Events: `{}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	for _, task := range []*HookTask{
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventIssues},
	} {
		_, err := CreateHookTask(t.Context(), task)
		require.NoError(t, err)
	}

	tasks, count, err := ListHookTasks(t.Context(), ListHookTaskOptions{
		ListOptions: db.ListOptions{Page: 1, PageSize: 10},
		HookID:      hook.ID,
		EventType:   webhook_module.HookEventPush,
		Status:      "success",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Len(t, tasks, 1)
	assert.True(t, tasks[0].IsSucceed)
}

func TestReplayHookTaskByIDIsScopedAndAuditable(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://example.com/replay", ContentType: ContentTypeJSON, Events: `{}`}
	otherHook := &Webhook{RepoID: 3, URL: "https://example.com/other", ContentType: ContentTypeJSON, Events: `{}`}
	require.NoError(t, db.Insert(t.Context(), hook, otherHook))
	source, err := CreateHookTask(t.Context(), &HookTask{
		HookID: hook.ID, PayloadContent: `{"ref":"main"}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: false,
	})
	require.NoError(t, err)

	replay, err := ReplayHookTaskByID(t.Context(), hook.ID, source.ID, 42)
	require.NoError(t, err)
	assert.Equal(t, source.ID, replay.ReplayOfID)
	assert.EqualValues(t, 42, replay.ReplayByUserID)
	assert.Equal(t, source.PayloadContent, replay.PayloadContent)
	assert.False(t, replay.IsDelivered)
	assert.NotEqual(t, source.UUID, replay.UUID)

	_, err = ReplayHookTaskByID(t.Context(), otherHook.ID, source.ID, 42)
	assert.True(t, IsErrHookTaskNotExist(err))
	_, err = ReplayHookTaskByID(t.Context(), hook.ID, replay.ID, 42)
	assert.True(t, IsErrHookTaskNotExist(err))
}

func TestListHookTasksPendingFailureAndPagination(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://example.com/pagination", ContentType: ContentTypeJSON, Events: `{}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	for _, task := range []*HookTask{
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventPush, IsDelivered: true},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventIssues},
		{HookID: hook.ID, PayloadVersion: 2, EventType: webhook_module.HookEventIssues},
	} {
		_, err := CreateHookTask(t.Context(), task)
		require.NoError(t, err)
	}

	_, count, err := ListHookTasks(t.Context(), ListHookTaskOptions{HookID: hook.ID, Status: HookTaskStatusFailure})
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)

	_, count, err = ListHookTasks(t.Context(), ListHookTaskOptions{HookID: hook.ID, Status: HookTaskStatusPending})
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)

	_, count, err = ListHookTasks(t.Context(), ListHookTaskOptions{HookID: hook.ID, Status: HookTaskStatusPending, EventType: webhook_module.HookEventPush})
	require.NoError(t, err)
	assert.EqualValues(t, 0, count)

	tasks, count, err := ListHookTasks(t.Context(), ListHookTaskOptions{
		ListOptions: db.ListOptions{Page: 2, PageSize: 2},
		HookID:      hook.ID,
	})
	require.NoError(t, err)
	assert.EqualValues(t, 5, count) // count ignores pagination
	assert.Len(t, tasks, 2)
	for i := 1; i < len(tasks); i++ {
		assert.Greater(t, tasks[i-1].ID, tasks[i].ID) // newest first
	}
}

func TestGetHookTaskByHookID(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{RepoID: 1, IsActive: true})
	task := unittest.AssertExistsAndLoadBean(t, &HookTask{HookID: hook.ID})

	loaded, err := GetHookTaskByHookID(t.Context(), hook.ID, task.ID)
	require.NoError(t, err)
	assert.Equal(t, task.ID, loaded.ID)

	_, err = GetHookTaskByHookID(t.Context(), unittest.NonexistentID, task.ID)
	assert.True(t, IsErrHookTaskNotExist(err))
}

func TestReplayHookTaskByIDLeavesSourceUntouched(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://example.com/replay-source", ContentType: ContentTypeJSON, Events: `{}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	source, err := CreateHookTask(t.Context(), &HookTask{
		HookID: hook.ID, PayloadContent: `{"ref":"main"}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true,
	})
	require.NoError(t, err)

	_, err = ReplayHookTaskByID(t.Context(), hook.ID, source.ID, 1)
	require.NoError(t, err)

	reloaded := unittest.AssertExistsAndLoadBean(t, &HookTask{ID: source.ID})
	assert.Equal(t, source.UUID, reloaded.UUID)
	assert.Equal(t, `{"ref":"main"}`, reloaded.PayloadContent)
	assert.Zero(t, reloaded.ReplayOfID)
	assert.Zero(t, reloaded.ReplayByUserID)
	assert.True(t, reloaded.IsDelivered)
	assert.True(t, reloaded.IsSucceed)
}

func TestCreateHookTask(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{OwnerID: 3, IsActive: true})
	hookTask := &HookTask{HookID: hook.ID, PayloadVersion: 2}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)
}

func TestUpdateHookTask(t *testing.T) {
	hook := unittest.AssertExistsAndLoadBean(t, &Webhook{OwnerID: 3, IsActive: true})
	hookTask := &HookTask{HookID: hook.ID, PayloadVersion: 2}
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)

	hookTask.PayloadContent = "new payload content"
	hookTask.IsDelivered = true
	unittest.AssertNotExistsBean(t, hookTask)
	assert.NoError(t, UpdateHookTask(t.Context(), hookTask))
	unittest.AssertExistsAndLoadBean(t, hookTask)
}

func TestCleanupHookTaskTable_PerWebhook_DeletesDelivered(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup1", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    true,
		Delivered:      timeutil.TimeStampNanoNow(),
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), PerWebhook, 168*time.Hour, 0))
	unittest.AssertNotExistsBean(t, hookTask)
}

func TestCleanupHookTaskTable_PerWebhook_LeavesUndelivered(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup2", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    false,
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), PerWebhook, 168*time.Hour, 0))
	unittest.AssertExistsAndLoadBean(t, hookTask)
}

func TestCleanupHookTaskTable_PerWebhook_LeavesMostRecentTask(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup3", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    true,
		Delivered:      timeutil.TimeStampNanoNow(),
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), PerWebhook, 168*time.Hour, 1))
	unittest.AssertExistsAndLoadBean(t, hookTask)
}

func TestCleanupHookTaskTable_OlderThan_DeletesDelivered(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup4", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    true,
		Delivered:      timeutil.TimeStampNano(time.Now().AddDate(0, 0, -8).UnixNano()),
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), OlderThan, 168*time.Hour, 0))
	unittest.AssertNotExistsBean(t, hookTask)
}

func TestCleanupHookTaskTable_OlderThan_LeavesUndelivered(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup5", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    false,
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), OlderThan, 168*time.Hour, 0))
	unittest.AssertExistsAndLoadBean(t, hookTask)
}

func TestCleanupHookTaskTable_OlderThan_LeavesTaskEarlierThanAgeToDelete(t *testing.T) {
	hook := &Webhook{RepoID: 3, URL: "https://www.example.com/cleanup6", ContentType: ContentTypeJSON, Events: `{"push_only":true}`}
	require.NoError(t, db.Insert(t.Context(), hook))
	hookTask := &HookTask{
		HookID:         hook.ID,
		IsDelivered:    true,
		Delivered:      timeutil.TimeStampNano(time.Now().AddDate(0, 0, -6).UnixNano()),
		PayloadVersion: 2,
	}
	unittest.AssertNotExistsBean(t, hookTask)
	_, err := CreateHookTask(t.Context(), hookTask)
	assert.NoError(t, err)
	unittest.AssertExistsAndLoadBean(t, hookTask)

	assert.NoError(t, CleanupHookTaskTable(t.Context(), OlderThan, 168*time.Hour, 0))
	unittest.AssertExistsAndLoadBean(t, hookTask)
}
