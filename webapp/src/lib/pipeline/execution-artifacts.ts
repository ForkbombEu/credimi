// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type {
	WorkflowExecutionResult,
	WorkflowExecutionSummary
} from '$lib/workflows/queries.types';

export type PipelineExecutionArtifacts = {
	results: Array<WorkflowExecutionResult>;
	maestro_screenshots?: string[];
	report?: string;
	fcafReport?: string;
	fcafReportPdf?: string;
	/** The Credimi Headless Wallet exchange log of the run. */
	headlessWalletLog?: string;
};

export function fromApiSummary(
	summary: Partial<WorkflowExecutionSummary>
): PipelineExecutionArtifacts | undefined {
	const hasResults = (summary.results?.length ?? 0) > 0;
	const hasReport = Boolean(summary.report);
	const hasFCAFReport = Boolean(summary.fcaf_report);
	const hasFCAFReportPdf = Boolean(summary.fcaf_report_pdf);
	const hasHeadlessWalletLog = Boolean(summary.headless_wallet_log);
	if (!hasResults && !hasReport && !hasFCAFReport && !hasFCAFReportPdf && !hasHeadlessWalletLog)
		return undefined;
	return {
		results: summary.results ?? [],
		maestro_screenshots: summary.maestro_screenshots ?? [],
		report: summary.report,
		fcafReport: summary.fcaf_report,
		fcafReportPdf: summary.fcaf_report_pdf,
		headlessWalletLog: summary.headless_wallet_log
	};
}

export function fromEnrichedRecord(record: {
	artifacts?: PipelineExecutionArtifacts & {
		fcaf_report?: string;
		fcaf_report_pdf?: string;
		headless_wallet_log?: string;
	};
}): PipelineExecutionArtifacts | undefined {
	if (!record.artifacts) return undefined;
	const { results, report } = record.artifacts;
	const fcafReport = record.artifacts.fcafReport ?? record.artifacts.fcaf_report;
	const fcafReportPdf = record.artifacts.fcafReportPdf ?? record.artifacts.fcaf_report_pdf;
	const headlessWalletLog =
		record.artifacts.headlessWalletLog ?? record.artifacts.headless_wallet_log;
	const hasResults = (results?.length ?? 0) > 0;
	const hasReport = Boolean(report);
	const hasFCAFReport = Boolean(fcafReport);
	const hasFCAFReportPdf = Boolean(fcafReportPdf);
	const hasHeadlessWalletLog = Boolean(headlessWalletLog);
	if (!hasResults && !hasReport && !hasFCAFReport && !hasFCAFReportPdf && !hasHeadlessWalletLog)
		return undefined;
	return {
		results: results ?? [],
		maestro_screenshots: record.artifacts.maestro_screenshots ?? [],
		report,
		fcafReport,
		fcafReportPdf,
		headlessWalletLog
	};
}
