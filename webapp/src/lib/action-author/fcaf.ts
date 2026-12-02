// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { DeviceRecord } from '$lib/pipeline/device/types';
import type { Status as QueueStatus } from '$lib/pipeline/queue';

import type { BadgeVariant } from '@/components/ui/badge';

import { m } from '@/i18n';
import { createSessionStorageHandlers } from '@/utils/storage';

import type {
	AuthorDevice,
	AuthoringMode,
	FcafPipelineRun,
	FcafPipelineVerdict,
	FcafReplay,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRoleRun,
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

/** What the wallet's coverage says of a role. */
export type CoverageVerdict =
	| 'passed'
	| 'unsupported'
	| 'finding'
	| 'failing'
	| 'blocked'
	| 'unrecorded'
	| 'incomplete'
	| 'stale'
	| 'missing'
	| 'unmanaged';

/**
 * The coverage verdict of a role: a current or incomplete action the last pipeline run covered
 * shows the pipeline's verdict; otherwise a current action shows the agent's verdict on it.
 */
export function coverageVerdict(role: FcafRoleCoverage): CoverageVerdict {
	switch (role.status) {
		case 'current':
		case 'incomplete':
			if (verifiedByPipeline(role)) return role.verdict as FcafPipelineVerdict;
			return role.status === 'current' ? role.result || 'unrecorded' : 'incomplete';
		case 'stale':
			return 'stale';
		case 'unmanaged':
			return 'unmanaged';
		default:
			return 'missing';
	}
}

/** Whether the role's verdict comes from the last pipeline run. */
export function verifiedByPipeline(role: FcafRoleCoverage): boolean {
	return role.verdict_source === 'pipeline' && role.verdict !== '';
}

/**
 * The roles with a current or incomplete action (written), those with an incomplete one
 * (incomplete: written, not replayed on every request), those whose current action has a
 * recorded verdict (recorded), those whose recorded verdict passed (supported), those the
 * pipeline verified (verified), how many of those got each pipeline verdict (verdicts) and those
 * whose action an FCAF session saved without a review (unreviewed).
 */
export function coverageCounts(roles: FcafRoleCoverage[]): {
	total: number;
	written: number;
	incomplete: number;
	recorded: number;
	supported: number;
	verified: number;
	verdicts: Record<FcafPipelineVerdict, number>;
	unreviewed: number;
} {
	const current = roles.filter((r) => r.status === 'current');
	const incomplete = roles.filter((r) => r.status === 'incomplete').length;
	const recorded = current.filter((r) => r.result !== '');
	const verified = roles.filter(
		(r) => (r.status === 'current' || r.status === 'incomplete') && verifiedByPipeline(r)
	);
	const verdicts: Record<FcafPipelineVerdict, number> = {
		passed: 0,
		finding: 0,
		failing: 0,
		blocked: 0
	};
	for (const role of verified) {
		const verdict = role.verdict as FcafPipelineVerdict;
		if (Object.hasOwn(verdicts, verdict)) verdicts[verdict]++;
	}
	return {
		total: roles.length,
		written: current.length + incomplete,
		incomplete,
		recorded: recorded.length,
		supported: recorded.filter((r) => r.result === 'passed').length,
		verified: verified.length,
		verdicts,
		unreviewed: roles.filter((r) => r.unreviewed).length
	};
}

/** n over total as a rounded percentage; 0 when total is 0. */
export function percent(n: number, total: number): number {
	return total === 0 ? 0 : Math.round((100 * n) / total);
}

const COVERAGE_LABELS: Record<CoverageVerdict, () => string> = {
	passed: m.Fcaf_role_passed,
	unsupported: m.Fcaf_role_unsupported,
	finding: m.Fcaf_role_finding,
	failing: m.Fcaf_run_role_failing,
	blocked: m.Fcaf_role_blocked,
	unrecorded: m.Fcaf_coverage_unrecorded,
	incomplete: m.Fcaf_coverage_incomplete,
	stale: m.Fcaf_coverage_stale,
	missing: m.Fcaf_coverage_missing,
	unmanaged: m.Fcaf_coverage_unmanaged
};

const COVERAGE_VARIANTS: Record<CoverageVerdict, BadgeVariant> = {
	passed: 'default',
	unsupported: 'outline',
	finding: 'destructive',
	failing: 'destructive',
	blocked: 'outline',
	unrecorded: 'secondary',
	incomplete: 'outline',
	stale: 'outline',
	missing: 'secondary',
	unmanaged: 'outline'
};

/** The label of a coverage verdict. */
export function coverageLabel(verdict: CoverageVerdict): string {
	return COVERAGE_LABELS[verdict]();
}

/** The badge variant of a coverage verdict. */
export function coverageVariant(verdict: CoverageVerdict): BadgeVariant {
	return COVERAGE_VARIANTS[verdict];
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

/** Fixture IDs counted by scenario (shortFixture before `#`), in first-seen order. */
export function groupFixtures(ids: string[]): { scenario: string; count: number }[] {
	const counts = new Map<string, number>();
	for (const id of ids) {
		const scenario = shortFixture(id).split('#')[0];
		counts.set(scenario, (counts.get(scenario) ?? 0) + 1);
	}
	return [...counts].map(([scenario, count]) => ({ scenario, count }));
}

/** A test ID without its suite prefix: `WS_RP_` or `WS_AP_`. */
export function shortTestId(id: string): string {
	return id.replace(/^WS_(RP|AP)_/, '');
}

/** The pipeline's verdict on the role, undefined when the verdict does not come from the pipeline. */
function pipelineVerdict(role: FcafRoleCoverage): string | undefined {
	return verifiedByPipeline(role) ? role.verdict : undefined;
}

/**
 * The sentence that says what happened to the role in the last FCAF run: the wallet failing the
 * role's check, the role's failed tests, where its action stopped, its passed tests, blocked or
 * not run. Undefined when none applies (an agent's verdict not verified yet, a missing, stale or
 * incomplete action).
 */
export function roleHeadline(role: FcafRoleCoverage): string | undefined {
	const run = role.run;
	const verdict = pipelineVerdict(role);
	if (run?.status === 'finding' && run.finding_steps > 0) {
		return m.Fcaf_row_wallet_did({
			count: run.finding_steps,
			total: run.steps_run,
			fails_when: role.fails_when
		});
	}
	if (verdict === 'finding' && run && run.tests_failed > 0) {
		return m.Fcaf_row_tests_failed({
			count: run.tests_failed,
			tests: headlineMono(role) ?? ''
		});
	}
	if (run?.status === 'failing') {
		const count = run.failed_steps || 1;
		return run.failed_command
			? m.Fcaf_row_action_broke({ count, command: run.failed_command })
			: m.Fcaf_row_action_broke_no_command({ count });
	}
	if (verdict === 'passed' && run) {
		return run.tests_run > 0
			? m.Fcaf_row_passed({ count: run.tests_run })
			: m.Fcaf_row_passed_no_tests();
	}
	if (verdict === 'blocked') return m.Fcaf_row_blocked();
	if (run?.status === 'not_run') return m.Fcaf_row_not_run();
	return undefined;
}

/**
 * The identifiers roleHeadline names, shown in monospace: the failed tests (shortTestId) or the
 * Maestro command the action stopped at; undefined when the headline names none.
 */
export function headlineMono(role: FcafRoleCoverage): string | undefined {
	const run = role.run;
	if (!run || (run.status === 'finding' && run.finding_steps > 0)) return undefined;
	if (pipelineVerdict(role) === 'finding' && run.tests_failed > 0) {
		return run.failed_tests.map(shortTestId).join(', ');
	}
	if (run.status === 'failing' && run.failed_command) return run.failed_command;
	return undefined;
}

/**
 * The requests the role's headline is about: those where the wallet failed the role's check,
 * those where the action stopped (both at most 32), or those an incomplete action was not
 * replayed on; empty for any other row.
 */
export function headlineRequests(role: FcafRoleCoverage): string[] {
	const run = role.run;
	if (run?.status === 'finding' && run.finding_steps > 0) return run.finding_fixtures;
	if (pipelineVerdict(role) === 'finding' && run && run.tests_failed > 0) return [];
	if (run?.status === 'failing') return run.failed_fixtures;
	if (roleHeadline(role) === undefined && coverageVerdict(role) === 'incomplete') {
		return role.missing_fixtures;
	}
	return [];
}

/** How many failing or finding requests a run lists at most (the server's MaxFCAFFailedFixtures). */
const maxListedRequests = 32;

/**
 * How many requests the headline is about: the failing or finding steps of the run, else the
 * listed requests.
 */
function headlineRequestsCount(role: FcafRoleCoverage): number {
	const run = role.run;
	if (run?.status === 'finding' && run.finding_steps > 0) return run.finding_steps;
	if (run?.status === 'failing') return run.failed_steps;
	return headlineRequests(role).length;
}

/**
 * " (showing the first 32)" when the server cut headlineRequests at maxListedRequests, else
 * empty. The count is in steps and the list in distinct fixtures, so a shorter list was not cut.
 */
function headlineRequestsShowing(role: FcafRoleCoverage): string {
	const shown = headlineRequests(role).length;
	return headlineRequestsCount(role) > shown && shown === maxListedRequests
		? ` (${m.Fcaf_row_showing_first({ count: shown })})`
		: '';
}

/**
 * The label of the toggle that lists headlineRequests: how many requests the headline is about,
 * and, when the list was cut, how many it shows.
 */
export function headlineRequestsLabel(role: FcafRoleCoverage): string {
	return (
		m.Fcaf_row_show_requests({ count: headlineRequestsCount(role) }) +
		headlineRequestsShowing(role)
	);
}

/**
 * The scenarios of headlineRequests, each with how many of the listed requests it has, and,
 * when the list was cut, how many it shows.
 */
export function headlineRequestsScenarios(role: FcafRoleCoverage): string {
	return (
		groupFixtures(headlineRequests(role))
			.map((g) => `${g.scenario} ×${g.count}`)
			.join(' · ') + headlineRequestsShowing(role)
	);
}

/**
 * The roles a fix session works on: a current or incomplete action the wallet's last FCAF run
 * found failing.
 */
export function fixableRoles(roles: FcafRoleCoverage[]): FcafRoleCoverage[] {
	return roles.filter(
		(r) =>
			(r.status === 'current' || r.status === 'incomplete') &&
			r.verdict === 'failing' &&
			r.verdict_source === 'pipeline'
	);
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

const RUN_LABELS: Record<FcafRoleRun['status'], () => string> = {
	ok: m.Fcaf_run_role_ok,
	failing: m.Fcaf_run_role_failing,
	finding: m.Fcaf_role_finding,
	not_run: m.Fcaf_run_role_not_run
};

const RUN_VARIANTS: Record<FcafRoleRun['status'], BadgeVariant> = {
	ok: 'secondary',
	failing: 'destructive',
	finding: COVERAGE_VARIANTS.finding,
	not_run: 'outline'
};

/**
 * The badge of how a role's action did in the last FCAF run; none when that run did not include
 * it or when the role's verdict already comes from it.
 */
export function roleRunBadge(
	role: FcafRoleCoverage
): { label: string; variant: BadgeVariant } | undefined {
	const run = role.run;
	if (!run || verifiedByPipeline(role) || !Object.hasOwn(RUN_LABELS, run.status)) {
		return undefined;
	}
	return { label: RUN_LABELS[run.status](), variant: RUN_VARIANTS[run.status] };
}

const RUN_STATUS_LABELS: Record<FcafRunStatus, () => string> = {
	completed: m.Fcaf_run_status_completed,
	failed: m.Fcaf_run_status_failed,
	canceled: m.Fcaf_run_status_canceled,
	terminated: m.Fcaf_run_status_terminated,
	timed_out: m.Fcaf_run_status_timed_out,
	continued_as_new: m.Fcaf_run_status_continued_as_new
};

/** The label of a finished run's status; the status itself for an unknown one. */
function runStatusLabel(status: string): string {
	return Object.hasOwn(RUN_STATUS_LABELS, status)
		? RUN_STATUS_LABELS[status as FcafRunStatus]()
		: status;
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

/**
 * The last FCAF run's summary line: "N over M tests passed", or how the run ended when it
 * stopped before validating any test.
 */
export function runSummaryLine(summary: FcafRunSummary): string {
	if (summary.total === 0 && summary.status) {
		return m.Fcaf_run_ended_without_report({ status: runStatusLabel(summary.status) });
	}
	return m.Fcaf_run_summary({ pass: summary.pass, total: summary.total });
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
