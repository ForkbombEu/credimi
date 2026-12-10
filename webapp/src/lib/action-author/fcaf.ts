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
	AuthorDevice,
	AuthoringMode,
	FcafPipelineRun,
	FcafReadiness,
	FcafReplay,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRunStatus,
	FcafRunSummary
} from './api';

import { toDeviceRecords } from './builds';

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

const STATUS_VARIANTS: Record<string, BadgeVariant> = {
	passed: 'default',
	pending: 'secondary',
	working: 'secondary',
	unsupported: 'outline',
	finding: 'destructive',
	skipped: 'outline',
	blocked: 'destructive'
};

/** The badge variant of a role's campaign status; outline for an unknown one. */
export function roleStatusVariant(status: string): BadgeVariant {
	return Object.hasOwn(STATUS_VARIANTS, status) ? STATUS_VARIANTS[status] : 'outline';
}

const STATUS_LABELS: Record<string, () => string> = {
	pending: m.Fcaf_role_pending,
	working: m.Fcaf_role_working,
	passed: m.Fcaf_role_passed,
	unsupported: m.Fcaf_role_unsupported,
	finding: m.Fcaf_role_finding,
	blocked: m.Fcaf_role_blocked,
	skipped: m.Fcaf_role_skipped
};

/** The label of a role's campaign status; the status itself for an unknown one. */
export function roleStatusLabel(status: string): string {
	return Object.hasOwn(STATUS_LABELS, status) ? STATUS_LABELS[status]() : status;
}

const REPLAY_LABELS: Record<FcafReplay['status'], () => string> = {
	passed: m.Fcaf_role_passed,
	finding: m.Fcaf_role_finding,
	action_failed: m.Fcaf_replay_action_failed
};

const REPLAY_VARIANTS: Record<FcafReplay['status'], BadgeVariant> = {
	passed: 'default',
	finding: 'destructive',
	action_failed: 'outline'
};

/** The label of a replay's status; the status itself for an unknown one. */
export function replayStatusLabel(status: string): string {
	return Object.hasOwn(REPLAY_LABELS, status)
		? REPLAY_LABELS[status as FcafReplay['status']]()
		: status;
}

/** The badge variant of a replay's status; outline for an unknown one. */
export function replayStatusVariant(status: string): BadgeVariant {
	return Object.hasOwn(REPLAY_VARIANTS, status)
		? REPLAY_VARIANTS[status as FcafReplay['status']]
		: 'outline';
}

/** The readiness states in the coverage sheet's order: what needs work first. */
export const READINESS_ORDER: readonly FcafReadiness[] = [
	'broken',
	'cannot_judge',
	'to_write',
	'out_of_date',
	'partly_checked',
	'not_possible',
	'not_run',
	'ready'
];

/** The roles sorted by readiness (READINESS_ORDER), then by name. */
export function sortByReadiness(roles: FcafRoleCoverage[]): FcafRoleCoverage[] {
	const rank = (r: FcafRoleCoverage) => READINESS_ORDER.indexOf(r.readiness);
	return [...roles].sort(
		(a, b) => rank(a) - rank(b) || (a.role < b.role ? -1 : a.role > b.role ? 1 : 0)
	);
}

const READINESS_LABELS: Record<FcafReadiness, () => string> = {
	broken: m.Fcaf_readiness_broken,
	cannot_judge: m.Fcaf_readiness_cannot_judge,
	to_write: m.Fcaf_readiness_to_write,
	out_of_date: m.Fcaf_readiness_out_of_date,
	partly_checked: m.Fcaf_readiness_partly_checked,
	not_possible: m.Fcaf_readiness_not_possible,
	not_run: m.Fcaf_readiness_not_run,
	ready: m.Fcaf_readiness_ready
};

/** The badge label of a readiness state. */
export function readinessLabel(readiness: FcafReadiness): string {
	return READINESS_LABELS[readiness]();
}

const WARNING_BADGE = 'border-yellow-600/50 text-yellow-600 dark:border-yellow-600';
const MUTED_BADGE = 'text-muted-foreground';

const READINESS_BADGES: Record<FcafReadiness, { variant: BadgeVariant; class: string }> = {
	broken: { variant: 'destructive', class: '' },
	cannot_judge: { variant: 'outline', class: MUTED_BADGE },
	to_write: { variant: 'outline', class: WARNING_BADGE },
	out_of_date: { variant: 'outline', class: WARNING_BADGE },
	partly_checked: { variant: 'outline', class: WARNING_BADGE },
	not_possible: { variant: 'secondary', class: MUTED_BADGE },
	not_run: { variant: 'secondary', class: MUTED_BADGE },
	ready: { variant: 'outline', class: 'border-green-700/50 text-green-700' }
};

/** The badge variant and colour of a readiness state. */
export function readinessBadge(readiness: FcafReadiness): { variant: BadgeVariant; class: string } {
	return READINESS_BADGES[readiness];
}

/**
 * A PocketBase or RFC 3339 date as `DD MMM YYYY, HH:mm` in the user's timezone; empty when it does
 * not parse. PocketBase separates date and time with a space, which not every browser parses.
 */
export function runDateTime(value: string): string {
	const date = dayjs(value.replace(' ', 'T'));
	return date.isValid() ? date.format('DD MMM YYYY, HH:mm') : '';
}

/**
 * The reason line of a role's readiness. A broken role's line names the Maestro command it stopped
 * at (readiness_detail.failed_command, shown in monospace), or the requests it reported as passed
 * that the wallet never received; brokenScenarios lists where. A role that can't be judged names
 * the scenarios where the run couldn't show whether the wallet received the request; a ready role
 * counts the requests the wallet failed.
 */
export function readinessReason(role: FcafRoleCoverage): string {
	const detail = role.readiness_detail;
	switch (role.readiness) {
		case 'to_write':
			return role.status === 'unmanaged'
				? m.Fcaf_reason_unmanaged()
				: m.Fcaf_reason_to_write();
		case 'out_of_date':
			return m.Fcaf_reason_out_of_date();
		case 'not_possible':
			return detail.note || m.Fcaf_reason_not_possible();
		case 'broken': {
			const counts = { count: detail.broken_steps, total: detail.steps_run };
			if (detail.failed_command) {
				return m.Fcaf_reason_broken({ command: detail.failed_command, ...counts });
			}
			return detail.false_pass_steps > 0
				? m.Fcaf_reason_broken_false_pass({
						count: detail.false_pass_steps,
						total: detail.steps_run
					})
				: m.Fcaf_reason_broken_no_command(counts);
		}
		case 'cannot_judge':
			return detail.scenarios.length > 0
				? m.Fcaf_reason_cannot_judge_in({ scenarios: detail.scenarios.join(' · ') })
				: m.Fcaf_reason_cannot_judge();
		case 'partly_checked':
			return m.Fcaf_reason_partly_checked({
				done: detail.checked_kinds,
				total: detail.total_kinds
			});
		case 'ready': {
			const date = formatExecutionDate(detail.run_date) ?? '';
			return detail.finding_steps > 0
				? m.Fcaf_reason_ready_findings({
						date,
						count: detail.finding_steps,
						total: detail.steps_run
					})
				: m.Fcaf_reason_ready({ date });
		}
		case 'not_run':
			return role.fcaf_replays.length > 0 || role.result !== ''
				? m.Fcaf_reason_not_run_checked()
				: m.Fcaf_reason_not_run_written();
	}
}

/** "in: …" with the scenarios a broken role stopped in; undefined for any other row or none. */
export function brokenScenarios(role: FcafRoleCoverage): string | undefined {
	if (role.readiness !== 'broken' || role.readiness_detail.scenarios.length === 0) {
		return undefined;
	}
	return m.Fcaf_reason_broken_in({ scenarios: role.readiness_detail.scenarios.join(' · ') });
}

/**
 * The coverage sheet's header: how many roles are ready of all, then how many to write, to fix
 * (broken) and to check (partly checked, out of date, or can't be judged), leaving out those that
 * are none.
 */
export function readinessHeadline(counts: Record<FcafReadiness, number>, total: number): string {
	const parts = [m.Fcaf_readiness_header_ready({ ready: counts.ready, total })];
	if (counts.to_write) parts.push(m.Fcaf_readiness_header_to_write({ count: counts.to_write }));
	if (counts.broken) parts.push(m.Fcaf_readiness_header_to_fix({ count: counts.broken }));
	const check = counts.partly_checked + counts.out_of_date + counts.cannot_judge;
	if (check) parts.push(m.Fcaf_readiness_header_to_check({ count: check }));
	return parts.join(' · ');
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

/** The suite prefixes of fixture IDs, which every fixture of the suite repeats. */
const FIXTURE_PREFIXES = [
	'fcaf-wallet-solution-relying-party-',
	'fcaf-wallet-solution-attestation-provider-'
];

/**
 * A fixture ID without its suite prefix and without the `.yaml` of its scenario file:
 * `fcaf-wallet-solution-relying-party-status-reference-rejection#offer` becomes
 * `status-reference-rejection#offer`.
 */
export function shortFixture(id: string): string {
	const prefix = FIXTURE_PREFIXES.find((p) => id.startsWith(p));
	const short = prefix ? id.slice(prefix.length) : id;
	return short.replace(/\.yaml#/, '#');
}

/** The roles a fix session works on: those whose action is broken. */
export function fixableRoles(roles: FcafRoleCoverage[]): FcafRoleCoverage[] {
	return roles.filter((r) => r.readiness === 'broken');
}

/**
 * The scenarios to run again after a fix: those of the fixtures where the last FCAF run failed
 * roles whose current or incomplete action was saved after that run (run failing, verdict not
 * from the pipeline), except roles saved with a wallet finding (result finding: the kept action
 * fails there again by construction). Unique and sorted.
 */
export function affectedScenarios(roles: FcafRoleCoverage[]): string[] {
	const scenarios = new Set<string>();
	for (const role of roles) {
		if (role.status !== 'current' && role.status !== 'incomplete') continue;
		if (role.run?.verdict !== 'failing' || role.verdict_source === 'pipeline') continue;
		if (role.result === 'finding') continue;
		for (const fixture of role.run.failed_fixtures ?? []) {
			const scenario = fixture.split('#')[0];
			if (scenario) scenarios.add(scenario);
		}
	}
	return [...scenarios].sort();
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

/** The devices an FCAF validation can run on: Android ones; a pipeline needs no agent, only an online device. */
export function fcafDeviceRecords(devices: AuthorDevice[]): DeviceRecord[] {
	return toDeviceRecords(devices, new Set(['android'])).map((record) => ({
		...record,
		unavailableReason: undefined
	}));
}

/** The device an FCAF validation should use: an online Android one, fewest runs ahead first; ties keep list order. */
export function fcafPreferredDevice(devices: AuthorDevice[]): AuthorDevice | undefined {
	let preferred: AuthorDevice | undefined;
	for (const d of devices) {
		if (d.platform !== 'android' || !d.is_online) continue;
		if (!preferred || (d.runs_ahead ?? 0) < (preferred.runs_ahead ?? 0)) preferred = d;
	}
	return preferred;
}

/** The guidance typed in the start dialog, kept until the session page sends it as the first message. */
export const fcafGuidance = (sessionId: string) =>
	createSessionStorageHandlers<{ text: string }>(`action_author_fcaf_guidance:${sessionId}`);
