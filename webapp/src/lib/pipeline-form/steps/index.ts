// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { PipelineStepType } from '$lib/pipeline/types';

import { m } from '@/i18n';

import type { AnyConfig } from './types';

import { conformanceCheckStepConfig } from './conformance-check';
import { customCheckStepConfig } from './custom-integration';
import { fcafValidationStepConfig } from './fcaf-validation';
import { headlessWalletStepConfig } from './headless-wallet';
import * as hubSteps from './hub-item';
import * as utilsSteps from './utils-steps';
import { walletActionStepConfig } from './wallet-action';

//

export const utilsConfigs: AnyConfig[] = [
	utilsSteps.emailStepConfig,
	utilsSteps.httpRequestStepConfig,
	utilsSteps.jsonParseStepConfig
];

export const coreConfigs: AnyConfig[] = [
	walletActionStepConfig,
	headlessWalletStepConfig,
	hubSteps.credentialsStepConfig,
	hubSteps.useCaseVerificationStepConfig,
	conformanceCheckStepConfig,
	customCheckStepConfig
];

export const configs: AnyConfig[] = [...coreConfigs, fcafValidationStepConfig, ...utilsConfigs];

export function getConfigByType(type: PipelineStepType): AnyConfig | undefined {
	return configs.find((c) => c.use === type);
}

export function getConfigByTypeOrThrow(type: PipelineStepType): AnyConfig {
	const config = getConfigByType(type);
	if (!config) throw new Error(m.Pipeline_form_unknown_step_type({ type }));
	return config;
}

export * from './types';
export * from './utils';
