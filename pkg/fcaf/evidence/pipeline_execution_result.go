// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package evidence

import (
	"encoding/json"
	"fmt"
)

type PipelineExecutionResult struct {
	Output any `json:"output,omitempty"`
}

func DecodePipelineExecutionResult(raw any) (PipelineExecutionResult, error) {
	if result, ok := raw.(PipelineExecutionResult); ok {
		return result, nil
	}

	data, err := json.Marshal(raw)
	if err != nil {
		return PipelineExecutionResult{}, fmt.Errorf("marshal pipeline execution result: %w", err)
	}

	var result PipelineExecutionResult
	if err := json.Unmarshal(data, &result); err != nil {
		return PipelineExecutionResult{}, fmt.Errorf("decode pipeline execution result: %w", err)
	}
	return result, nil
}
