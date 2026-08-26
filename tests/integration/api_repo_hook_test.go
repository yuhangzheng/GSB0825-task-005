// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"testing"

	auth_model "gitea.dev/models/auth"
	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	webhook_model "gitea.dev/models/webhook"
	api "gitea.dev/modules/structs"
	webhook_module "gitea.dev/modules/webhook"
	"gitea.dev/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPICreateHook(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 37})
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: repo.OwnerID})

	// user1 is an admin user
	session := loginUser(t, "user1")
	token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteRepository)
	req := NewRequestWithJSON(t, "POST", fmt.Sprintf("/api/v1/repos/%s/%s/%s", owner.Name, repo.Name, "hooks"), api.CreateHookOption{
		Type: "gitea",
		Config: api.CreateHookOptionConfig{
			"content_type": "json",
			"url":          "http://example.com/",
		},
		AuthorizationHeader: "Bearer s3cr3t",
		Name:                "  CI notifications  ",
	}).AddTokenAuth(token)
	resp := MakeRequest(t, req, http.StatusCreated)

	apiHook := DecodeJSON(t, resp, &api.Hook{})
	assert.Equal(t, "http://example.com/", apiHook.Config["url"])
	// the stored authorization header is a secret and must never be returned by the API
	assert.Empty(t, apiHook.AuthorizationHeader)
	assert.Equal(t, "CI notifications", apiHook.Name)

	// a read-scoped token must not be able to read back the authorization header
	readToken := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeReadRepository)
	getReq := NewRequest(t, "GET", fmt.Sprintf("/api/v1/repos/%s/%s/hooks/%d", owner.Name, repo.Name, apiHook.ID)).
		AddTokenAuth(readToken)
	getResp := MakeRequest(t, getReq, http.StatusOK)
	assert.NotContains(t, getResp.Body.String(), "s3cr3t")

	newName := "Deploy hook"
	patchReq := NewRequestWithJSON(t, "PATCH", fmt.Sprintf("/api/v1/repos/%s/%s/hooks/%d", owner.Name, repo.Name, apiHook.ID), api.EditHookOption{
		Name: &newName,
	}).AddTokenAuth(token)
	patchResp := MakeRequest(t, patchReq, http.StatusOK)
	patched := DecodeJSON(t, patchResp, &api.Hook{})
	assert.Equal(t, newName, patched.Name)

	hooksURL := fmt.Sprintf("/api/v1/repos/%s/%s/hooks", owner.Name, repo.Name)

	// Create with Name field omitted: Name should be ""
	req2 := NewRequestWithJSON(t, "POST", hooksURL, api.CreateHookOption{
		Type: "gitea",
		Config: api.CreateHookOptionConfig{
			"content_type": "json",
			"url":          "http://example.com/",
		},
	}).AddTokenAuth(token)
	resp2 := MakeRequest(t, req2, http.StatusCreated)
	created := DecodeJSON(t, resp2, &api.Hook{})
	assert.Empty(t, created.Name)

	hookURL := fmt.Sprintf("/api/v1/repos/%s/%s/hooks/%d", owner.Name, repo.Name, created.ID)

	// PATCH with Name set: existing Name must be updated
	setName := "original"
	setReq := NewRequestWithJSON(t, "PATCH", hookURL, api.EditHookOption{
		Name: &setName,
	}).AddTokenAuth(token)
	MakeRequest(t, setReq, http.StatusOK)

	// PATCH without Name field: name must remain "original"
	patchReq2 := NewRequestWithJSON(t, "PATCH", hookURL, api.EditHookOption{}).AddTokenAuth(token)
	patchResp2 := MakeRequest(t, patchReq2, http.StatusOK)
	notCleared := DecodeJSON(t, patchResp2, &api.Hook{})
	assert.Equal(t, "original", notCleared.Name)

	// PATCH with Name: "" explicitly: Name should be cleared to ""
	clearReq := NewRequestWithJSON(t, "PATCH", hookURL, api.EditHookOption{
		Name: new(""),
	}).AddTokenAuth(token)
	clearResp := MakeRequest(t, clearReq, http.StatusOK)
	cleared := DecodeJSON(t, clearResp, &api.Hook{})
	assert.Empty(t, cleared.Name)
}

func TestAPIRepoHookDeliveries(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	repo1 := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: repo1.OwnerID})

	hook := &webhook_model.Webhook{
		RepoID:      repo1.ID,
		URL:         "http://example.com/deliveries",
		ContentType: webhook_model.ContentTypeJSON,
		Events:      `{}`,
		IsActive:    true,
	}
	require.NoError(t, db.Insert(t.Context(), hook))
	delivered, err := webhook_model.CreateHookTask(t.Context(), &webhook_model.HookTask{
		HookID: hook.ID, PayloadContent: `{"ref":"main"}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventPush, IsDelivered: true, IsSucceed: true,
	})
	require.NoError(t, err)
	_, err = webhook_model.CreateHookTask(t.Context(), &webhook_model.HookTask{
		HookID: hook.ID, PayloadContent: `{"number":1}`, PayloadVersion: 2,
		EventType: webhook_module.HookEventIssues, IsDelivered: true,
	})
	require.NoError(t, err)

	hookURL := fmt.Sprintf("/api/v1/repos/%s/%s/hooks/%d", owner.Name, repo1.Name, hook.ID)

	// unauthenticated requests are rejected
	MakeRequest(t, NewRequest(t, "GET", hookURL+"/deliveries"), http.StatusUnauthorized)

	// a user without repo admin permission cannot list deliveries
	user4Session := loginUser(t, "user4")
	user4Token := getTokenForLoggedInUser(t, user4Session, auth_model.AccessTokenScopeReadRepository)
	MakeRequest(t, NewRequest(t, "GET", hookURL+"/deliveries").AddTokenAuth(user4Token), http.StatusForbidden)

	ownerSession := loginUser(t, owner.Name)
	ownerToken := getTokenForLoggedInUser(t, ownerSession, auth_model.AccessTokenScopeWriteRepository)

	// filtered list exposes the filtered total count
	listResp := MakeRequest(t, NewRequest(t, "GET", hookURL+"/deliveries?status=failure").AddTokenAuth(ownerToken), http.StatusOK)
	assert.Equal(t, "1", listResp.Header().Get("X-Total-Count"))
	var deliveries []*api.HookDelivery
	DecodeJSON(t, listResp, &deliveries)
	require.Len(t, deliveries, 1)
	assert.Equal(t, "failure", deliveries[0].Status)
	assert.Equal(t, "issues", deliveries[0].Event)

	MakeRequest(t, NewRequest(t, "GET", hookURL+"/deliveries?status=bogus").AddTokenAuth(ownerToken), http.StatusUnprocessableEntity)

	getResp := MakeRequest(t, NewRequest(t, "GET", fmt.Sprintf("%s/deliveries/%d", hookURL, delivered.ID)).AddTokenAuth(ownerToken), http.StatusOK)
	delivery := DecodeJSON(t, getResp, &api.HookDelivery{})
	assert.Equal(t, "success", delivery.Status)
	assert.Zero(t, delivery.ReplayOfID)

	// replay queues a new audited delivery without touching the source
	replayResp := MakeRequest(t, NewRequest(t, "POST", fmt.Sprintf("%s/deliveries/%d/attempts", hookURL, delivered.ID)).AddTokenAuth(ownerToken), http.StatusAccepted)
	replay := DecodeJSON(t, replayResp, &api.HookDelivery{})
	assert.Equal(t, "pending", replay.Status)
	assert.Equal(t, delivered.ID, replay.ReplayOfID)
	assert.Equal(t, owner.ID, replay.ReplayByUserID)
	assert.NotEqual(t, delivered.UUID, replay.UUID)

	source := unittest.AssertExistsAndLoadBean(t, &webhook_model.HookTask{ID: delivered.ID})
	assert.Zero(t, source.ReplayOfID)
}
