// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// OID4VPRequestObjectMemberValidator checks one member of the signed Request
// Object payload the Wallet received, addressed by an RFC 6901 JSON Pointer, so
// a negative test proves the defect it needs in the request actually delivered
// (for example a client_metadata without vp_formats_supported). Exactly one of
// present, type and equals states the expectation.
type OID4VPRequestObjectMemberValidator struct{}

func (OID4VPRequestObjectMemberValidator) ID() string { return "oid4vp.request_object_member" }

func (OID4VPRequestObjectMemberValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Pointer string          `json:"pointer"`
		Present *bool           `json:"present"`
		Type    string          `json:"type"`
		Equals  json.RawMessage `json:"equals"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	expectations := 0
	if params.Present != nil {
		expectations++
	}
	if params.Type != "" {
		expectations++
	}
	if len(params.Equals) > 0 {
		expectations++
	}
	if !strings.HasPrefix(params.Pointer, "/") || expectations != 1 {
		return Result{
			Status:  StatusError,
			Message: "pointer (starting with /) and exactly one of present, type or equals are required",
		}
	}
	payload, err := compactJWTPart(input.Value, 1)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	value, found := resolveJSONPointer(payload, params.Pointer)
	switch {
	case params.Present != nil:
		if found != *params.Present {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"Request Object member %s is %s, expected %s",
					params.Pointer,
					presence(found),
					presence(*params.Present),
				),
			}
		}
	case params.Type != "":
		if !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("Request Object member %s is absent", params.Pointer),
			}
		}
		if actual := jsonTypeName(value); actual != params.Type {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"Request Object member %s is a JSON %s, expected %s",
					params.Pointer,
					actual,
					params.Type,
				),
			}
		}
	default:
		if !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("Request Object member %s is absent", params.Pointer),
			}
		}
		var want any
		if err := json.Unmarshal(params.Equals, &want); err != nil {
			return Result{Status: StatusError, Message: "equals is not JSON: " + err.Error()}
		}
		if !reflect.DeepEqual(value, want) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"Request Object member %s is %v, expected %v",
					params.Pointer,
					value,
					want,
				),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("Request Object member %s is as expected", params.Pointer),
	}
}

func presence(present bool) string {
	if present {
		return "present"
	}
	return "absent"
}

// resolveJSONPointer walks objects and arrays by RFC 6901 reference tokens.
func resolveJSONPointer(document any, pointer string) (any, bool) {
	current := document
	for _, token := range strings.Split(pointer[1:], "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[token]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		default:
			return nil, false
		}
	}
	return current, true
}
