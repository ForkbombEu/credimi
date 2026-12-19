// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/common/v1"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/failure/v1"
	historypb "go.temporal.io/api/history/v1"
	temporalmocks "go.temporal.io/sdk/mocks"
	"golang.org/x/crypto/bcrypt"
)

func TestPayloadTemporalPayload(t *testing.T) {
	t.Parallel()

	require.Nil(t, (*Payload)(nil).temporalPayload())

	data := base64.StdEncoding.EncodeToString([]byte(`"hello"`))
	encoding := base64.StdEncoding.EncodeToString([]byte("json/plain"))
	payload := (&Payload{
		Metadata: map[string]string{"encoding": encoding},
		Data:     &data,
	}).temporalPayload()
	require.Equal(t, []byte(`"hello"`), payload.GetData())
	require.Equal(t, []byte("json/plain"), payload.GetMetadata()["encoding"])
	require.Equal(t, "hello", workflowengine.DecodeStringPayload(payload))
}

func TestCalculateAndFormatDuration(t *testing.T) {
	t.Parallel()

	require.Equal(t, "", calculateDuration("", ""))
	require.Equal(t, "", calculateDuration("invalid", "2025-01-01T00:00:00Z"))

	start := "2025-01-01T00:00:00Z"
	end := "2025-01-01T00:00:01.500Z"
	require.Equal(t, "1s", calculateDuration(start, end))

	require.Equal(t, "", formatDuration(-1*time.Second))
	require.Equal(t, "1s", formatDuration(1500*time.Millisecond))
}

func TestFetchWorkflowFailure(t *testing.T) {
	t.Parallel()

	t.Run("no events", func(t *testing.T) {
		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-1",
				"run-1",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{}, nil).
			Once()

		result, _ := fetchWorkflowFailure(context.Background(), mockClient, "wf-1", "run-1")
		require.Nil(t, result)
		mockClient.AssertExpectations(t)
	})

	t.Run("close event without failure message", func(t *testing.T) {
		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-2",
				"run-2",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(context.Background(), mockClient, "wf-2", "run-2")
		require.Nil(t, result)
		mockClient.AssertExpectations(t)
	})

	t.Run("close event with failure message", func(t *testing.T) {
		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-3",
				"run-3",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{
									Message: "boom",
								},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(context.Background(), mockClient, "wf-3", "run-3")
		require.NotNil(t, result)
		require.Equal(t, "boom", *result)
		mockClient.AssertExpectations(t)
	})

	t.Run("close event with structured workflow error", func(t *testing.T) {
		payload, err := json.Marshal(workflowengine.WorkflowError{
			Code:         "CRE302",
			Summary:      "StepCI checks failed",
			Message:      "One or more StepCI assertions failed.",
			ActivityName: "Run an automation workflow of API calls",
		})
		require.NoError(t, err)

		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-structured",
				"run-structured",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{
									Message: "StepCI checks failed: One or more StepCI assertions failed.",
									FailureInfo: &failure.Failure_ApplicationFailureInfo{
										ApplicationFailureInfo: &failure.ApplicationFailureInfo{
											Type: "CRE302",
											Details: &common.Payloads{
												Payloads: []*common.Payload{{Data: payload}},
											},
										},
									},
								},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(
			context.Background(),
			mockClient,
			"wf-structured",
			"run-structured",
		)
		require.NotNil(t, result)
		require.Equal(
			t,
			"CRE302: [Run an automation workflow of API calls] StepCI checks failed: One or more StepCI assertions failed.",
			*result,
		)
		mockClient.AssertExpectations(t)
	})

	t.Run("activity wrapper uses structured cause workflow error", func(t *testing.T) {
		payload, err := json.Marshal(workflowengine.WorkflowError{
			Code:         "CRE302",
			Summary:      "StepCI checks failed",
			Message:      "One or more StepCI assertions failed.",
			ActivityName: "Run an automation workflow of API calls",
		})
		require.NoError(t, err)

		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-activity-wrapper",
				"run-activity-wrapper",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{
									Message: "activity error",
									Cause: &failure.Failure{
										Message: "StepCI checks failed: One or more StepCI assertions failed.",
										FailureInfo: &failure.Failure_ApplicationFailureInfo{
											ApplicationFailureInfo: &failure.ApplicationFailureInfo{
												Type: "CRE302",
												Details: &common.Payloads{
													Payloads: []*common.Payload{{Data: payload}},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(
			context.Background(),
			mockClient,
			"wf-activity-wrapper",
			"run-activity-wrapper",
		)
		require.NotNil(t, result)
		require.Equal(
			t,
			"CRE302: [Run an automation workflow of API calls] StepCI checks failed: One or more StepCI assertions failed.",
			*result,
		)
		mockClient.AssertExpectations(t)
	})

	t.Run("size limit failure uses cause message", func(t *testing.T) {
		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-4",
				"run-4",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{
									Message: "Failure exceeds size limit.",
									Cause: &failure.Failure{
										Message: "StepCI checks failed: One or more StepCI assertions failed.",
									},
								},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(context.Background(), mockClient, "wf-4", "run-4")
		require.NotNil(t, result)
		require.Equal(t, "StepCI checks failed: One or more StepCI assertions failed.", *result)
		mockClient.AssertExpectations(t)
	})

	t.Run("failure reason is redacted like the failed steps", func(t *testing.T) {
		payload, err := json.Marshal(workflowengine.WorkflowError{
			Code:    "CRE229",
			Summary: "Pipeline failed",
			Message: "PIN 123456 rejected at openid4vp://authorize?request_uri=https://v/r/1",
			Details: map[string]any{
				"errors": []workflowengine.WorkflowError{{
					Code:    "CRE301",
					Summary: "Command execution failed",
					Details: map[string]any{
						"step_id": "present",
						"args":    []string{"-e", "PIN=123456"},
					},
				}},
			},
		})
		require.NoError(t, err)

		mockClient := &temporalmocks.Client{}
		mockClient.
			On(
				"GetWorkflowHistory",
				mock.Anything,
				"wf-redacted",
				"run-redacted",
				false,
				enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			).
			Return(&fakeHistoryIterator{
				events: []*historypb.HistoryEvent{
					{
						Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
							WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
								Failure: &failure.Failure{
									Message: "Pipeline failed",
									FailureInfo: &failure.Failure_ApplicationFailureInfo{
										ApplicationFailureInfo: &failure.ApplicationFailureInfo{
											Type: "CRE229",
											Details: &common.Payloads{
												Payloads: []*common.Payload{{Data: payload}},
											},
										},
									},
								},
							},
						},
					},
				},
			}, nil).
			Once()

		result, _ := fetchWorkflowFailure(
			context.Background(),
			mockClient,
			"wf-redacted",
			"run-redacted",
		)
		require.NotNil(t, result)
		require.Equal(
			t,
			"CRE229: Pipeline failed: PIN ${PIN} rejected at openid4vp://authorize?…",
			*result,
		)
		mockClient.AssertExpectations(t)
	})
}

func TestRunStepFailures(t *testing.T) {
	t.Parallel()

	step := func(id string) workflowengine.WorkflowError {
		return workflowengine.WorkflowError{
			Code:    "CRE301",
			Summary: "Command execution failed",
			Details: map[string]any{"step_id": id},
		}
	}

	t.Run("child pipeline steps are flattened", func(t *testing.T) {
		t.Parallel()
		child := workflowengine.WorkflowError{
			Code:    "CRE229",
			Summary: "Pipeline failed",
			Details: map[string]any{
				"step_id": "child",
				"errors":  []workflowengine.WorkflowError{step("inner-a"), step("inner-b")},
			},
		}
		failure := workflowengine.WorkflowError{
			Code: "CRE229",
			Details: map[string]any{
				"errors": []workflowengine.WorkflowError{step("first"), child, step("last")},
			},
		}

		got, total := runStepFailures(failure)
		require.Equal(t, 4, total)
		ids := make([]string, 0, len(got))
		for _, entry := range got {
			ids = append(ids, entry.StepID)
		}
		require.Equal(t, []string{"first", "inner-a", "inner-b", "last"}, ids)
	})

	t.Run("capped at fifty", func(t *testing.T) {
		t.Parallel()
		steps := make([]workflowengine.WorkflowError, 0, 60)
		for i := range 60 {
			steps = append(steps, step(fmt.Sprintf("step-%d", i)))
		}
		failure := workflowengine.WorkflowError{Details: map[string]any{"errors": steps}}

		got, total := runStepFailures(failure)
		require.Len(t, got, maxRunStepFailures)
		require.Equal(t, 60, total)
	})

	t.Run("stderr becomes the output tail", func(t *testing.T) {
		t.Parallel()
		entry := step("build")
		entry.Details["stderr"] = "error: device offline"
		failure := workflowengine.WorkflowError{
			Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
		}

		got, _ := runStepFailures(failure)
		require.Len(t, got, 1)
		require.Empty(t, got[0].FailedCommand)
		require.Equal(t, "error: device offline", got[0].OutputTail)
	})

	t.Run("parameter values and request links are redacted", func(t *testing.T) {
		t.Parallel()
		entry := step("present")
		entry.Message = "Opened openid4vp://authorize?request_uri=https%3A%2F%2Fverifier%2Fr%2F1 for 1234-5678"
		entry.Details["args"] = []any{
			"test", "--udid", "emulator-5554",
			"-e", "PIN=123456",
			"-e", "PIN_PREFIX=1234",
			"-e", "SHORT=abc",
			"-e", "LINK=haip-vp://open?request=secret#frag",
			"flow.yaml",
		}
		entry.Details["stdout"] = strings.Join([]string{
			`Open link haip-vp://open?request=secret#frag... COMPLETED`,
			`Open link https://wallet.example/start?request_uri=https://v/r/2&state=s COMPLETED`,
			`Open link https://wallet.example/help?topic=pin... COMPLETED`,
			`Input text 123456... FAILED`,
			`abc stays`,
		}, "\n")
		entry.Details["flow_report"] = map[string]any{"failed_command": "Input text 123456"}
		failure := workflowengine.WorkflowError{
			Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
		}

		got, _ := runStepFailures(failure)
		require.Len(t, got, 1)
		require.Equal(
			t,
			"Command execution failed: Opened openid4vp://authorize?… for ${PIN_PREFIX}-5678",
			got[0].Cause,
		)
		require.Equal(t, "Input text ${PIN}", got[0].FailedCommand)
		require.Equal(t, strings.Join([]string{
			`Open link haip-vp://open?…... COMPLETED`,
			`Open link https://wallet.example/start?… COMPLETED`,
			`Open link https://wallet.example/help?topic=pin... COMPLETED`,
			`Input text ${PIN}... FAILED`,
			`abc stays`,
		}, "\n"), got[0].OutputTail)
	})

	t.Run("stderr is redacted", func(t *testing.T) {
		t.Parallel()
		entry := step("install")
		entry.Details["args"] = []string{"-e", "TOKEN=s3cr3t-value"}
		entry.Details["stderr"] = "error: s3cr3t-value rejected at eu-eaap://x/y?offer=1"
		failure := workflowengine.WorkflowError{
			Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
		}

		got, _ := runStepFailures(failure)
		require.Len(t, got, 1)
		require.Equal(t, "error: ${TOKEN} rejected at eu-eaap://x/y?…", got[0].OutputTail)
	})

	t.Run("links are stripped before parameter values are replaced", func(t *testing.T) {
		t.Parallel()
		for _, parameter := range []string{"SCHEME=openid4vp", "PART=openid", "PARAM=request_uri"} {
			entry := step("present")
			entry.Details["args"] = []string{"-e", parameter}
			entry.Details["stderr"] = strings.Join([]string{
				"openid4vp://?request_uri=https://v/r/abc",
				"https://wallet.example/start?request_uri=https://v/r/def",
			}, "\n")
			failure := workflowengine.WorkflowError{
				Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
			}

			got, _ := runStepFailures(failure)
			require.Len(t, got, 1, parameter)
			require.NotContains(t, got[0].OutputTail, "/r/abc", parameter)
			require.NotContains(t, got[0].OutputTail, "/r/def", parameter)
			require.Contains(t, got[0].OutputTail, "https://wallet.example/start?…", parameter)
		}
	})

	t.Run("request and credential offer links are stripped", func(t *testing.T) {
		t.Parallel()
		entry := step("offer")
		entry.Details["stderr"] = strings.Join([]string{
			"https://wallet.example/a?request=eyJhbGciOi.secret",
			"https://wallet.example/b?x=1&credential_offer=%7B%22secret%22%7D",
			"https://wallet.example/c?credential_offer_uri=https://issuer/o/1",
			"https://wallet.example/d/openid4vp%3A%2F%2F%3Frequest_uri%3Dhttps%3A%2F%2Fv%2Fr%2F2",
			"https://wallet.example/e?link=openid4vp%3A%2F%2F%3Frequest_uri%3Dhttps%3A%2F%2Fv%2Fr%2F3",
			"https://wallet.example/f?prerequest=1",
		}, "\n")
		failure := workflowengine.WorkflowError{
			Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
		}

		got, _ := runStepFailures(failure)
		require.Len(t, got, 1)
		require.Equal(t, strings.Join([]string{
			"https://wallet.example/a?…",
			"https://wallet.example/b?…",
			"https://wallet.example/c?…",
			"https://wallet.example/d/openid4vp%3A%2F%2F?…",
			"https://wallet.example/e?…",
			"https://wallet.example/f?prerequest=1",
		}, "\n"), got[0].OutputTail)
	})

	t.Run("cause and command are capped", func(t *testing.T) {
		t.Parallel()
		entry := step("long")
		entry.Message = strings.Repeat("x", 5000)
		entry.Details["stdout"] = "Tap on \"" + strings.Repeat("y", 5000) + "\"... FAILED"
		entry.Details["flow_report"] = map[string]any{
			"failed_command": "Tap on \"" + strings.Repeat("y", 5000) + "\"",
		}
		failure := workflowengine.WorkflowError{
			Details: map[string]any{"errors": []workflowengine.WorkflowError{entry}},
		}

		got, _ := runStepFailures(failure)
		require.Len(t, got, 1)
		require.Len(t, []rune(got[0].Cause), maxRunStepFailureText)
		require.Len(t, []rune(got[0].FailedCommand), maxRunStepFailureText)
	})
}

func TestGetStringFromMap(t *testing.T) {
	t.Parallel()

	require.Equal(t, "", getStringFromMap(nil, "key"))
	require.Equal(t, "", getStringFromMap(map[string]any{"key": 123}, "key"))
	require.Equal(t, "value", getStringFromMap(map[string]any{"key": "value"}, "key"))
}

func seedInternalAdminKey(t testing.TB, app *tests.TestApp) {
	t.Helper()

	superuser, err := app.FindAuthRecordByEmail("_superusers", "admin@example.org")
	require.NoError(t, err)
	coll, err := app.FindCollectionByNameOrId("api_keys")
	require.NoError(t, err)
	hash, err := bcrypt.GenerateFromPassword([]byte("internal-test-api-key"), bcrypt.MinCost)
	require.NoError(t, err)

	record := core.NewRecord(coll)
	record.Set("name", "internal-test-key")
	record.Set("key", string(hash))
	record.Set("user", "")
	record.Set("superuser", superuser.Id)
	record.Set("key_type", "internal_admin")
	record.Set("revoked", false)
	require.NoError(t, app.Save(record))
}
