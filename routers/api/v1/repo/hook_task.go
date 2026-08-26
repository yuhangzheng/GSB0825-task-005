// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repo

import (
	"net/http"

	"gitea.dev/models/webhook"
	webhook_module "gitea.dev/modules/webhook"
	"gitea.dev/routers/api/v1/utils"
	"gitea.dev/services/context"
	webhook_service "gitea.dev/services/webhook"
)

// ListHookDeliveries lists the delivery history of a repository hook
func ListHookDeliveries(ctx *context.APIContext) {
	// swagger:operation GET /repos/{owner}/{repo}/hooks/{id}/deliveries repository repoListHookDeliveries
	// ---
	// summary: List hook deliveries
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   description: owner of the repo
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   description: name of the repo
	//   type: string
	//   required: true
	// - name: id
	//   in: path
	//   description: id of the hook
	//   type: integer
	//   format: int64
	//   required: true
	// - name: page
	//   in: query
	//   description: page number of results to return (1-based)
	//   type: integer
	// - name: limit
	//   in: query
	//   description: page size of results
	//   type: integer
	// - name: status
	//   in: query
	//   description: filter deliveries by status
	//   type: string
	//   enum: [pending, success, failure]
	// - name: event
	//   in: query
	//   description: filter deliveries by event type
	//   type: string
	// responses:
	//   "200":
	//     "$ref": "#/responses/HookTaskList"
	//   "404":
	//     "$ref": "#/responses/notFound"
	//   "422":
	//     "$ref": "#/responses/validationError"

	hookID := ctx.PathParamInt64("id")
	if _, err := utils.GetRepoHook(ctx, ctx.Repo.Repository.ID, hookID); err != nil {
		return
	}

	status := ctx.FormTrim("status")
	switch status {
	case "", webhook.HookTaskStatusPending, webhook.HookTaskStatusSuccess, webhook.HookTaskStatusFailure:
	default:
		ctx.APIError(http.StatusUnprocessableEntity, "Invalid status: "+status)
		return
	}

	opts := webhook.ListHookTaskOptions{
		ListOptions: utils.GetListOptions(ctx),
		HookID:      hookID,
		EventType:   webhook_module.HookEventType(ctx.FormTrim("event")),
		Status:      status,
	}
	apiTasks, count, err := webhook_service.ListHookTasks(ctx, opts)
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}

	ctx.SetLinkHeader(count, opts.PageSize)
	ctx.SetTotalCountHeader(count)
	ctx.JSON(http.StatusOK, apiTasks)
}

// GetHookDelivery gets a single delivery of a repository hook
func GetHookDelivery(ctx *context.APIContext) {
	// swagger:operation GET /repos/{owner}/{repo}/hooks/{id}/deliveries/{delivery_id} repository repoGetHookDelivery
	// ---
	// summary: Get a hook delivery
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   description: owner of the repo
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   description: name of the repo
	//   type: string
	//   required: true
	// - name: id
	//   in: path
	//   description: id of the hook
	//   type: integer
	//   format: int64
	//   required: true
	// - name: delivery_id
	//   in: path
	//   description: id of the delivery
	//   type: integer
	//   format: int64
	//   required: true
	// responses:
	//   "200":
	//     "$ref": "#/responses/HookTask"
	//   "404":
	//     "$ref": "#/responses/notFound"

	hookID := ctx.PathParamInt64("id")
	if _, err := utils.GetRepoHook(ctx, ctx.Repo.Repository.ID, hookID); err != nil {
		return
	}

	apiTask, err := webhook_service.GetHookDelivery(ctx, hookID, ctx.PathParamInt64("delivery_id"))
	if err != nil {
		if webhook.IsErrHookTaskNotExist(err) {
			ctx.APIErrorNotFound()
		} else {
			ctx.APIErrorInternal(err)
		}
		return
	}
	ctx.JSON(http.StatusOK, apiTask)
}

// ReplayHookDelivery creates and enqueues a new delivery replaying an existing
// completed hook delivery
func ReplayHookDelivery(ctx *context.APIContext) {
	// swagger:operation POST /repos/{owner}/{repo}/hooks/{id}/deliveries/{delivery_id}/attempts repository repoReplayHookDelivery
	// ---
	// summary: Replay a hook delivery
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   description: owner of the repo
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   description: name of the repo
	//   type: string
	//   required: true
	// - name: id
	//   in: path
	//   description: id of the hook
	//   type: integer
	//   format: int64
	//   required: true
	// - name: delivery_id
	//   in: path
	//   description: id of the delivery to replay
	//   type: integer
	//   format: int64
	//   required: true
	// responses:
	//   "202":
	//     "$ref": "#/responses/HookTask"
	//   "404":
	//     "$ref": "#/responses/notFound"

	hookID := ctx.PathParamInt64("id")
	w, err := utils.GetRepoHook(ctx, ctx.Repo.Repository.ID, hookID)
	if err != nil {
		return
	}

	apiTask, err := webhook_service.ReplayHookTaskByID(ctx, w, ctx.PathParamInt64("delivery_id"), ctx.Doer.ID)
	if err != nil {
		if webhook.IsErrHookTaskNotExist(err) {
			ctx.APIErrorNotFound()
		} else {
			ctx.APIErrorInternal(err)
		}
		return
	}
	ctx.JSON(http.StatusAccepted, apiTask)
}
