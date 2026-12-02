// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { WorkflowStatusType } from '$lib/temporal';

import z from 'zod/v3';

//

/** Fields Credimi reads from Temporal describe (protojson) via /api/my/workflows/... */
export const workflowExecutionInfoSchema = z
	.object({
		execution: z.object({
			runId: z.string(),
			workflowId: z.string()
		}),
		type: z.object({
			name: z.string()
		}),
		status: z.string(),
		startTime: z.string().optional(),
		closeTime: z.string().optional(),
		memo: z.unknown().optional()
	})
	.passthrough();

export type WorkflowExecutionInfo = z.infer<typeof workflowExecutionInfoSchema>;

/** One failed step of a failed pipeline run. */
export const runStepFailureSchema = z.object({
	step_id: z.string(),
	code: z.string(),
	cause: z.string(),
	failed_command: z.string().optional(),
	output_tail: z.string().optional()
});

export type RunStepFailure = z.infer<typeof runStepFailureSchema>;

export const workflowResponseSchema = z
	.object({
		workflowExecutionInfo: workflowExecutionInfoSchema,
		failure_reason: z.string().optional(),
		failed_steps: z.array(runStepFailureSchema).optional(),
		failed_steps_total: z.number().int().optional(),
		devices: z
			.array(
				z.object({
					device_id: z.string(),
					name: z.string(),
					live_view: z.boolean()
				})
			)
			.optional()
	})
	.passthrough();

export type WorkflowResponse = z.infer<typeof workflowResponseSchema>;

/** Readable workflow status labels (plus Unspecified for unknown/empty). */
export type WorkflowStatus = WorkflowStatusType | 'Unspecified';
