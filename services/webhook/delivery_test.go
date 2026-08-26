// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package webhook

import (
	"testing"

	webhook_model "gitea.dev/models/webhook"
	webhook_module "gitea.dev/modules/webhook"

	"github.com/stretchr/testify/assert"
)

func TestDeliveryStatus(t *testing.T) {
	assert.Equal(t, "pending", deliveryStatus(&webhook_model.HookTask{}))
	assert.Equal(t, "success", deliveryStatus(&webhook_model.HookTask{IsDelivered: true, IsSucceed: true}))
	assert.Equal(t, "failure", deliveryStatus(&webhook_model.HookTask{IsDelivered: true}))
}

func TestToHookDeliveryMasksSensitiveHeadersWithoutMutating(t *testing.T) {
	req := &webhook_model.HookRequest{
		URL:        "https://example.com/hook",
		HTTPMethod: "POST",
		Headers: map[string]string{
			"Authorization": "Bearer secret",
			"cookie":        "session=secret",
			"X-Custom":      "keep",
		},
		Body: "{}",
	}
	task := &webhook_model.HookTask{
		ID:          7,
		HookID:      3,
		UUID:        "uuid-7",
		EventType:   webhook_module.HookEventPush,
		IsDelivered: true,
		IsSucceed:   true,
		RequestInfo: req,
	}

	d := ToHookDelivery(task)
	assert.Equal(t, "success", d.Status)
	assert.Equal(t, "[REDACTED]", d.Request.Headers["Authorization"])
	assert.Equal(t, "[REDACTED]", d.Request.Headers["cookie"])
	assert.Equal(t, "keep", d.Request.Headers["X-Custom"])

	// the source record must stay untouched
	assert.Equal(t, "Bearer secret", req.Headers["Authorization"])
	assert.Equal(t, "session=secret", req.Headers["cookie"])
}
