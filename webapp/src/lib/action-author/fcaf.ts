// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { DeviceRecord } from '$lib/pipeline/device/types';
import type { Status as QueueStatus } from '$lib/pipeline/queue';

import { formatExecutionDate } from '$lib/workflows/format-execution-time';
import dayjs from 'dayjs';

import type { BadgeVariant } from '@/components/ui/badge';

import { m } from '@/i18n';
import { createSessionStorageHandlers } from '@/utils/storage';

import type {
	AuthoringMode,
	FcafNotRunReason,
	FcafPipelineRun,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRunStatus,
	FcafRunStep,
	FcafRunStepStatus,
	FcafRunSummary,
	FcafState,
	FcafWalletFact
} from './api';

//

/** The build platforms a session of the mode can use: FCAF sessions run on Android only. */
export function modePlatforms(platforms: Set<string>, mode: AuthoringMode): Set<string> {
	if (mode === 'chat') return platforms;
	return platforms.has('android') ? new Set(['android']) : new Set();
}

/** The roles the campaign is done with: neither pending nor being written. */
export function progressDone(roles: FcafRoleProgress[]): number {
	return roles.filter((r) => r.status !== 'pending' && r.status !== 'working').length;
}

type Badge = { variant: BadgeVariant; class: string };

const SUCCESS_BADGE: Badge = { variant: 'outline', class: 'border-green-700/50 text-green-700' };
const WARNING_BADGE: Badge = {
	variant: 'outline',
	class: 'border-yellow-600/50 text-yellow-600 dark:border-yellow-600'
};
const MUTED_BADGE: Badge = { variant: 'secondary', class: 'text-muted-foreground' };
const DESTRUCTIVE_BADGE: Badge = { variant: 'destructive', class: '' };
const PLAIN_BADGE: Badge = { variant: 'outline', class: '' };

const STATUS_BADGES: Record<string, Badge> = {
	pending: MUTED_BADGE,
	working: MUTED_BADGE,
	saved: SUCCESS_BADGE,
	blocked: DESTRUCTIVE_BADGE,
	skipped: PLAIN_BADGE
};

/** The badge variant and colour of a role's campaign status; plain outline for an unknown one. */
export function roleStatusBadge(status: string): Badge {
	return Object.hasOwn(STATUS_BADGES, status) ? STATUS_BADGES[status] : PLAIN_BADGE;
}

const STATUS_LABELS: Record<string, () => string> = {
	pending: m.Fcaf_role_pending,
	working: m.Fcaf_role_working,
	saved: m.Fcaf_role_saved,
	blocked: m.Fcaf_role_blocked,
	skipped: m.Fcaf_role_skipped
};

/** The label of a role's campaign status; the status itself for an unknown one. */
export function roleStatusLabel(status: string): string {
	return Object.hasOwn(STATUS_LABELS, status) ? STATUS_LABELS[status]() : status;
}

/** The role states in the coverage sheet's order. */
const FCAF_STATES: readonly FcafState[] = [
	'failed',
	'to_write',
	'out_of_date',
	'not_run',
	'completed'
];

const STATE_LABELS: Record<FcafState, () => string> = {
	to_write: m.Fcaf_state_to_write,
	out_of_date: m.Fcaf_state_out_of_date,
	not_run: m.Fcaf_state_not_run,
	completed: m.Fcaf_state_completed,
	failed: m.Fcaf_state_failed
};

/** The badge label of a role state. */
export function stateLabel(state: FcafState): string {
	return STATE_LABELS[state]();
}

const STATE_BADGES: Record<FcafState, Badge> = {
	to_write: MUTED_BADGE,
	out_of_date: WARNING_BADGE,
	not_run: MUTED_BADGE,
	completed: SUCCESS_BADGE,
	failed: DESTRUCTIVE_BADGE
};

/** The badge variant and colour of a role state. */
export function stateBadge(state: FcafState): Badge {
	return STATE_BADGES[state];
}

/**
 * A PocketBase or RFC 3339 date as `DD MMM YYYY, HH:mm` in the user's timezone; empty when it does
 * not parse. PocketBase separates date and time with a space, which not every browser parses.
 */
export function runDateTime(value: string): string {
	const date = dayjs(value.replace(' ', 'T'));
	return date.isValid() ? date.format('DD MMM YYYY, HH:mm') : '';
}

/** The reason line of a role's state; a failed role's line counts its failed steps in the last pipeline. */
export function stateReason(role: FcafRoleCoverage): string {
	switch (role.state) {
		case 'to_write':
			return role.status === 'unmanaged'
				? m.Fcaf_reason_unmanaged()
				: m.Fcaf_reason_to_write();
		case 'out_of_date':
			return m.Fcaf_reason_out_of_date();
		case 'not_run':
			return m.Fcaf_reason_not_run();
		case 'completed':
			return m.Fcaf_reason_completed({
				date: formatExecutionDate(role.run!.run_date) ?? ''
			});
		case 'failed': {
			const run = role.run!;
			return m.Fcaf_reason_failed({
				failed: run.steps_failing,
				total: run.steps_ok + run.steps_failing + run.steps_not_run
			});
		}
	}
}

/** The coverage sheet's header: the count of each state that has roles, in FCAF_STATES order. */
export function stateHeadline(counts: Record<FcafState, number>): string {
	return FCAF_STATES.filter((s) => counts[s] > 0)
		.map((s) => `${counts[s]} ${stateLabel(s).toLowerCase()}`)
		.join(' · ');
}

const NOT_RUN_REASON_LABELS: Record<FcafNotRunReason, () => string> = {
	not_reached: m.Fcaf_not_run_reason_not_reached,
	device_disconnected: m.Fcaf_not_run_reason_device_disconnected,
	no_maestro_command: m.Fcaf_not_run_reason_no_maestro_command,
	earlier_action_failed: m.Fcaf_not_run_reason_earlier_action_failed,
	key_attestation_required: m.Fcaf_not_run_reason_key_attestation_required
};

const WALLET_LABELS: Record<FcafWalletFact, () => string> = {
	completed: m.Fcaf_wallet_completed,
	declined: m.Fcaf_wallet_declined,
	silent: m.Fcaf_wallet_silent,
	not_received: m.Fcaf_wallet_not_received,
	issued: m.Fcaf_wallet_issued
};

/** Keep the command or skip reason separate from Capture's observation. */
export function runStepFacts(step: FcafRunStep) {
	return {
		action:
			step.status === 'failing'
				? step.failed_command || m.Fcaf_step_no_command()
				: NOT_RUN_REASON_LABELS[step.not_run_reason](),
		wallet: step.wallet ? WALLET_LABELS[step.wallet]() : ''
	};
}

/**
 * What the fix picker says of a failed role: "failed at <command>" of its first failing step and
 * that step's wallet fact ("wallet: <fact>", empty without one); undefined when its listed steps,
 * capped, show no failing one.
 */
export function fixRoleFacts(
	role: FcafRoleCoverage
): { failedAt: string; wallet: string } | undefined {
	const step = role.run!.steps.find((s) => s.status === 'failing');
	if (!step) return undefined;
	const facts = runStepFacts(step);
	return {
		failedAt: m.Fcaf_step_failed_at({ command: facts.action }),
		wallet: facts.wallet && m.Fcaf_fix_wallet({ fact: facts.wallet })
	};
}

const ROLE_RUN_STATUS_LABELS: Record<FcafRunStepStatus, () => string> = {
	ok: m.Fcaf_state_completed,
	failing: m.Fcaf_state_failed,
	not_run: m.Fcaf_not_run
};

/** How a role's action did in a run: completed, failed or not run. */
export function roleRunStatusLabel(status: FcafRunStepStatus): string {
	return ROLE_RUN_STATUS_LABELS[status]();
}

const RUN_STATUS_LABELS: Record<FcafRunStatus, () => string> = {
	completed: m.Fcaf_run_status_completed,
	failed: m.Fcaf_run_status_failed,
	canceled: m.Fcaf_run_status_canceled,
	terminated: m.Fcaf_run_status_terminated,
	timed_out: m.Fcaf_run_status_timed_out,
	continued_as_new: m.Fcaf_run_status_continued_as_new
};

/**
 * The test results of the last FCAF run, the only ones the coverage sheet shows: "N passed,
 * M failed" (and "K blocked" when some were), or how the run ended when it ended without a report.
 */
export function runSummaryCounts(summary: FcafRunSummary): string {
	if (summary.status) {
		const status = Object.hasOwn(RUN_STATUS_LABELS, summary.status)
			? RUN_STATUS_LABELS[summary.status]()
			: summary.status;
		return m.Fcaf_run_ended_without_report({ status });
	}
	const counts = m.Fcaf_run_counts({ pass: summary.pass, fail: summary.fail });
	return summary.blocked > 0
		? `${counts}, ${m.Fcaf_run_blocked_count({ count: summary.blocked })}`
		: counts;
}

const QUEUE_STATUS_LABELS: Record<QueueStatus, () => string> = {
	queued: m.Fcaf_queue_status_queued,
	starting: m.Fcaf_queue_status_starting,
	running: m.Fcaf_queue_status_running,
	failed: m.Fcaf_queue_status_failed,
	canceled: m.Fcaf_queue_status_canceled,
	not_found: m.Fcaf_queue_status_not_found
};

/** The label of a queued FCAF run's queue status; the status itself for an unknown one. */
export function queueStatusLabel(status: string): string {
	return Object.hasOwn(QUEUE_STATUS_LABELS, status)
		? QUEUE_STATUS_LABELS[status as QueueStatus]()
		: status;
}

/** Where to follow a queued FCAF run: the run once it started, else its pipeline. */
export function pipelineRunLink(run: FcafPipelineRun): string {
	return run.run_url || run.pipeline_url;
}

/**
 * The devices an FCAF validation can run on: the Android ones of GET /api/mobile-devices; a
 * pipeline needs no agent, only an online device, and the list carries its own heartbeat online
 * status.
 */
export function fcafDeviceRecords(devices: DeviceRecord[]): DeviceRecord[] {
	return devices
		.filter((d) => d.platform === 'android')
		.map((d) => ({ ...d, statusKnown: true }));
}

/** The guidance typed in the start dialog, kept until the session page sends it as the first message. */
export const fcafGuidance = (sessionId: string) =>
	createSessionStorageHandlers<{ text: string }>(`action_author_fcaf_guidance:${sessionId}`);
