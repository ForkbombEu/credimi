// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('$lib', async () => {
	const { validateYaml } = await import('$lib/pipeline/validate-yaml');
	return { Pipeline: { validateYaml } };
});

vi.mock('./steps-builder.svelte', () => ({ default: class {} }));
vi.mock('$lib/layout/global-confirm.svelte', () => ({
	confirm: vi.fn()
}));

vi.mock('../steps/wallet-action/index.js', () => {
	class WalletActionStepForm {
		data: Record<string, unknown> = {};

		applyBulkWalletVersion(walletId: string, version: unknown) {
			const wallet = this.data.wallet as { id?: string } | undefined;
			if (wallet?.id !== walletId) return;
			this.data.version = version;
		}
	}

	function isMatchingMobileStepData(
		data: unknown
	): data is { kind: 'stored'; wallet: { id: string }; version: unknown } {
		return !!data && typeof data === 'object' && (data as { kind?: unknown }).kind === 'stored';
	}

	function applyWalletActionStepVersion(
		data: unknown,
		walletId: string,
		version: unknown
	): { kind: 'stored'; wallet: { id: string }; version: unknown } | undefined {
		if (!isMatchingMobileStepData(data)) return undefined;
		if (data.wallet.id !== walletId) return undefined;
		return { ...data, version };
	}

	return {
		WalletActionStepForm,
		isMatchingMobileStepData,
		applyWalletActionStepVersion,
		walletActionStepConfig: {
			serialize: (data: { version: string | { __canonified_path__: string } }) => ({
				action_id: 'org/w-a/action',
				version_id:
					data.version === 'installed_from_external_source'
						? 'installed_from_external_source'
						: (data.version as { __canonified_path__: string }).__canonified_path__
			})
		}
	};
});

import type { PipelineStepByType } from '$lib/pipeline/types.js';
import type { EnrichedStep } from '$pipeline-form/shared/enriched-step.js';
import type { WalletActionStepData } from '$pipeline-form/steps/wallet-action/types.js';

import { confirm } from '$lib/layout/global-confirm.svelte';
import { EXTERNAL_VERSION, GLOBAL_DEVICE } from '$pipeline-form/execution-target/types.js';
import { WalletActionStepForm } from '$pipeline-form/steps/wallet-action/index.js';

import { getBulkWalletVersionContext, isChangeWalletVersionAvailable } from './_partials/index.js';
import { LINK_TO_PREVIOUS, StepsBuilder } from './steps-builder.svelte.js';

const VALID_YAML = `name: test

steps:
  - use: debug
`;

function createBuilder() {
	return new StepsBuilder({
		steps: [],
		yamlPreview: () => VALID_YAML
	});
}

type BuilderInternal = {
	state: { mode: StepsBuilder['mode']; steps: unknown[] };
};

describe('StepsBuilder manual mode', () => {
	afterEach(() => {
		vi.clearAllMocks();
	});

	it('exposes isSavedManualPipeline from constructor props', () => {
		const builder = new StepsBuilder({
			steps: [],
			yamlPreview: () => VALID_YAML,
			isSavedManualPipeline: true
		});

		expect(builder.isSavedManualPipeline).toBe(true);
	});

	it('defaults isSavedManualPipeline to false', () => {
		const builder = createBuilder();

		expect(builder.isSavedManualPipeline).toBe(false);
	});

	it('yamlPreview tracks upstream yaml changes', () => {
		let name = 'first-pipeline';
		const builder = new StepsBuilder({
			steps: [],
			yamlPreview: () => `name: ${name}\n\nsteps:\n  - use: debug\n`
		});

		expect(builder.yamlPreview).toContain('first-pipeline');

		name = 'second-pipeline';

		expect(builder.yamlPreview).toContain('second-pipeline');
	});

	it('enterManualMode closes form mode and sets manual', () => {
		const builder = createBuilder();
		const exitFormState = vi.spyOn(builder, 'exitFormState');
		(builder as unknown as BuilderInternal).state.mode = {
			id: 'form',
			intent: 'add',
			config: {} as never,
			form: { onSubmit: vi.fn() } as never
		};

		builder.enterManualMode(VALID_YAML);

		expect(exitFormState).toHaveBeenCalledOnce();
		expect(builder.isManualMode).toBe(true);
		expect(builder.mode.id).toBe('manual');
		if (builder.mode.id === 'manual') {
			expect(builder.mode.editor.yaml).toBe(VALID_YAML);
			builder.mode.editor.dispose();
		}
	});

	it('exitManualMode returns to idle when not dirty', async () => {
		const builder = createBuilder();
		builder.enterManualMode(VALID_YAML);

		const ok = await builder.exitManualMode();

		expect(ok).toBe(true);
		expect(builder.mode.id).toBe('idle');
	});

	it('enterManualMode with locked sets isManualLocked', () => {
		const builder = createBuilder();
		builder.enterManualMode(VALID_YAML, { locked: true });

		expect(builder.isManualLocked).toBe(true);
		expect(builder.isManualMode).toBe(true);
		if (builder.mode.id === 'manual') builder.mode.editor.dispose();
	});

	it('exitManualMode is no-op when locked', async () => {
		const builder = createBuilder();
		builder.enterManualMode(VALID_YAML, { locked: true });
		if (builder.mode.id !== 'manual') throw new Error('expected manual mode');
		builder.mode.editor.yaml = `${VALID_YAML}\n`;

		const ok = await builder.exitManualMode();

		expect(confirm).not.toHaveBeenCalled();
		expect(ok).toBe(true);
		expect(builder.mode.id).toBe('manual');
		expect(builder.isManualLocked).toBe(true);
		if (builder.mode.id === 'manual') builder.mode.editor.dispose();
	});

	it('exitManualMode clears manualLocked when unlocked', async () => {
		const builder = createBuilder();
		builder.enterManualMode(VALID_YAML);

		const ok = await builder.exitManualMode();

		expect(ok).toBe(true);
		expect(builder.isManualLocked).toBe(false);
		expect(builder.mode.id).toBe('idle');
	});

	it('exitManualMode prompts when dirty and respects confirm', async () => {
		const builder = createBuilder();
		builder.enterManualMode(VALID_YAML);
		if (builder.mode.id !== 'manual') throw new Error('expected manual mode');
		builder.mode.editor.yaml = `${VALID_YAML}\n`;

		vi.mocked(confirm).mockResolvedValue(false);
		const cancelled = await builder.exitManualMode();
		expect(cancelled).toBe(false);
		expect(builder.mode.id).toBe('manual');

		vi.mocked(confirm).mockResolvedValue(true);
		const ok = await builder.exitManualMode();
		expect(ok).toBe(true);
		expect(builder.mode.id).toBe('idle');
	});
});

describe('StepsBuilder form mode', () => {
	function setFormMode(builder: StepsBuilder) {
		(builder as unknown as BuilderInternal).state.mode = {
			id: 'form',
			intent: 'add',
			config: {} as never,
			form: { onSubmit: vi.fn() } as never
		};
	}

	it('exposes isFormMode when form panel is open', () => {
		const builder = createBuilder();

		expect(builder.isFormMode).toBe(false);

		setFormMode(builder);

		expect(builder.isFormMode).toBe(true);
	});

	it('exposes isInCardEdit and editingUnit for edit intent only', () => {
		const builder = createBuilder();
		const internal = builder as unknown as BuilderInternal;

		expect(builder.isInCardEdit).toBe(false);
		expect(builder.editingUnit).toBeNull();

		setFormMode(builder);
		expect(builder.isInCardEdit).toBe(false);
		expect(builder.editingUnit).toBeNull();

		internal.state.mode = {
			id: 'form',
			intent: 'edit',
			stepIndex: 1,
			section: 'follow-ups',
			config: {} as never,
			form: { onSubmit: vi.fn() } as never
		};
		expect(builder.isInCardEdit).toBe(true);
		expect(builder.editingUnit).toEqual({ section: 'follow-ups', index: 1 });
	});

	it('blocks clone, delete, and reorder while in form mode', () => {
		const builder = createBuilder();
		builder.addDebugStep();
		builder.addDebugStep();
		const initialLength = builder.steps.length;

		setFormMode(builder);

		builder.deleteStep(0);
		builder.cloneStep(0);
		builder.shiftStep(0, 1);

		expect(builder.steps).toHaveLength(initialLength);
	});

	it('keeps stepKeys aligned and stable across insert, reorder, delete, and mutative edit', () => {
		const builder = createBuilder();
		builder.addDebugStep();
		builder.addDebugStep();
		expect(builder.stepKeys).toHaveLength(2);
		const [key0, key1] = builder.stepKeys;
		expect(key0).toBeTruthy();
		expect(key1).toBeTruthy();
		expect(key0).not.toBe(key1);

		builder.shiftStep(0, 1);
		expect(builder.stepKeys).toEqual([key1, key0]);

		builder.cloneStep(0);
		expect(builder.stepKeys).toHaveLength(3);
		expect(builder.stepKeys[0]).toBe(key1);
		expect(builder.stepKeys[2]).toBe(key0);
		expect(builder.stepKeys[1]).not.toBe(key0);
		expect(builder.stepKeys[1]).not.toBe(key1);

		builder.deleteStep(1);
		expect(builder.stepKeys).toEqual([key1, key0]);
	});
});

describe('StepsBuilder linked steps', () => {
	function rawStep(use: string, id: string, linked_to?: string) {
		return { use, id, with: {}, ...(linked_to ? { linked_to } : {}) };
	}

	function builderWith(...steps: object[]) {
		return new StepsBuilder({
			steps: steps.map((step) => [step, {}] as unknown as EnrichedStep),
			yamlPreview: () => VALID_YAML
		});
	}

	function links(builder: StepsBuilder) {
		return builder.steps.map(([step]) => ('linked_to' in step ? step.linked_to : undefined));
	}

	it('does nothing when linking the first step', () => {
		const builder = builderWith(rawStep('http-request', 'a'), rawStep('http-request', 'b'));

		expect(builder.canLinkToPrevious(0)).toBe(false);
		builder.setLinkedToPrevious(0, true);
		expect(links(builder)).toEqual([undefined, undefined]);

		builder.setLinkedToPrevious(1, true);
		expect(links(builder)).toEqual([undefined, LINK_TO_PREVIOUS]);
		builder.setLinkedToPrevious(1, false);
		expect(links(builder)).toEqual([undefined, undefined]);
	});

	it('cannot link to or from a debug step', () => {
		const builder = builderWith(
			rawStep('http-request', 'a'),
			{ use: 'debug' },
			rawStep('http-request', 'b')
		);

		expect(builder.canLinkToPrevious(1)).toBe(false);
		expect(builder.canLinkToPrevious(2)).toBe(false);
	});

	it('drops the link when cloning a step', () => {
		const builder = builderWith(
			rawStep('http-request', 'a'),
			rawStep('http-request', 'b', LINK_TO_PREVIOUS)
		);

		builder.cloneStep(1);

		expect(links(builder)).toEqual([undefined, LINK_TO_PREVIOUS, undefined]);
	});

	it('links a credimi-headless-wallet step to the deeplink step its operation reads', () => {
		const builder = builderWith(rawStep('credential-offer', 'offer'));
		const internal = builder as unknown as {
			stateManager: { run: (fn: (state: unknown) => void) => void };
			placeNewStep: (
				state: unknown,
				config: unknown,
				data: unknown,
				section: string
			) => boolean;
		};
		const config = { use: 'credimi-headless-wallet', serialize: (data: unknown) => data };
		const placeholder = '<deeplink-placeholder>';

		internal.stateManager.run((state) => {
			internal.placeNewStep(
				state,
				config,
				{ operation: 'receive', deeplink: placeholder },
				'steps'
			);
		});
		// present reads a use case verification, not the wallet step before it
		internal.stateManager.run((state) => {
			internal.placeNewStep(
				state,
				config,
				{ operation: 'present', deeplink: placeholder },
				'steps'
			);
		});

		expect(links(builder)).toEqual([undefined, LINK_TO_PREVIOUS, undefined]);
	});

	it('clears the link of the step that followed a cloned step', () => {
		const builder = builderWith(
			rawStep('http-request', 'a'),
			rawStep('http-request', 'b', LINK_TO_PREVIOUS),
			rawStep('http-request', 'c', LINK_TO_PREVIOUS)
		);

		builder.cloneStep(1);

		expect(links(builder)).toEqual([undefined, LINK_TO_PREVIOUS, undefined, undefined]);
	});

	it('keeps continue_on_error the same across a linked chain', () => {
		const continueOnError = (builder: StepsBuilder) =>
			builder.steps.map(([step]) =>
				'continue_on_error' in step ? step.continue_on_error : undefined
			);
		const builder = builderWith(
			{ ...rawStep('http-request', 'a'), continue_on_error: true },
			{ ...rawStep('http-request', 'b'), continue_on_error: false },
			{ ...rawStep('http-request', 'c', LINK_TO_PREVIOUS), continue_on_error: false },
			{ ...rawStep('http-request', 'd'), continue_on_error: false }
		);

		builder.setLinkedToPrevious(1, true);
		expect(continueOnError(builder)).toEqual([true, true, true, false]);

		builder.setContinueOnError(2, false);
		expect(continueOnError(builder)).toEqual([false, false, false, false]);
	});

	it('clears the link of a moved step and of the step that followed it', () => {
		const builder = builderWith(
			rawStep('http-request', 'a'),
			rawStep('http-request', 'b', LINK_TO_PREVIOUS),
			rawStep('http-request', 'c', LINK_TO_PREVIOUS),
			rawStep('http-request', 'd', LINK_TO_PREVIOUS)
		);

		builder.shiftStep(1, 1);

		expect(builder.steps.map(([step]) => ('id' in step ? step.id : undefined))).toEqual([
			'a',
			'c',
			'b',
			'd'
		]);
		expect(links(builder)).toEqual([undefined, undefined, undefined, undefined]);
	});

	it("clears the follower's link when deleting a step", () => {
		const builder = builderWith(
			rawStep('http-request', 'a'),
			rawStep('http-request', 'b', LINK_TO_PREVIOUS),
			rawStep('http-request', 'c', LINK_TO_PREVIOUS),
			rawStep('http-request', 'd', LINK_TO_PREVIOUS)
		);

		builder.deleteStep(1);

		expect(links(builder)).toEqual([undefined, undefined, LINK_TO_PREVIOUS]);
	});

	it('links a mobile step consuming a deeplink appended after a credential offer', () => {
		const builder = builderWith(rawStep('credential-offer', 'offer'));
		const internal = builder as unknown as {
			stateManager: { run: (fn: (state: unknown) => void) => void };
			placeNewStep: (
				state: unknown,
				config: unknown,
				data: unknown,
				section: string
			) => boolean;
		};
		const config = {
			use: 'mobile-automation',
			serialize: (data: unknown) => data
		};

		const deeplinkData = {
			action_id: 'a',
			version_id: 'v',
			parameters: { deeplink: '${{ offer.outputs }}' }
		};
		internal.stateManager.run((state) => {
			internal.placeNewStep(state, config, deeplinkData, 'steps');
		});
		internal.stateManager.run((state) => {
			internal.placeNewStep(state, config, { action_id: 'a', version_id: 'v' }, 'steps');
		});

		expect(links(builder)).toEqual([undefined, LINK_TO_PREVIOUS, undefined]);
	});
});

describe('StepsBuilder bulk wallet version sync', () => {
	type MobileAutomationStep = PipelineStepByType<'mobile-automation'>;

	const walletA = { id: 'w-a', name: 'Wallet A' } as never;
	const walletB = { id: 'w-b', name: 'Wallet B' } as never;
	const action = {
		id: 'a1',
		name: 'Action',
		canonified_name: 'action',
		wallet: 'w-a',
		code: ''
	} as never;

	function mobileStep(
		data: WalletActionStepData,
		withPayload: PipelineStepByType<'mobile-automation'>['with']
	): EnrichedStep {
		return [
			{
				use: 'mobile-automation',
				with: withPayload
			} as PipelineStepByType<'mobile-automation'>,
			data as never
		];
	}

	function stepData(
		wallet: typeof walletA,
		version: WalletActionStepData['version']
	): WalletActionStepData {
		return { kind: 'stored', wallet, version, device: GLOBAL_DEVICE, action };
	}

	it('shows the action only for matching steps when locked or more than one mobile step exists', () => {
		const soleStep = mobileStep(stepData(walletA, EXTERNAL_VERSION), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const matchingStep = mobileStep(stepData(walletA, EXTERNAL_VERSION), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const otherWallet = mobileStep(stepData(walletB, EXTERNAL_VERSION), {
			action_id: 'org/w-b/action',
			version_id: EXTERNAL_VERSION
		});

		expect(isChangeWalletVersionAvailable([soleStep], { locked: false })).toBe(false);
		expect(isChangeWalletVersionAvailable([soleStep], { locked: true })).toBe(true);
		expect(isChangeWalletVersionAvailable([soleStep, matchingStep], { locked: false })).toBe(
			true
		);
		expect(isChangeWalletVersionAvailable([soleStep, otherWallet], { locked: true })).toBe(
			false
		);
	});

	it('uses the open form lock state for the builder-level trigger', () => {
		const soleStep = mobileStep(stepData(walletA, EXTERNAL_VERSION), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const builder = new StepsBuilder({
			steps: [soleStep],
			yamlPreview: () => VALID_YAML
		});

		expect(builder.canOfferChangeWalletVersion()).toBe(false);

		(builder as unknown as BuilderInternal).state.mode = {
			id: 'form',
			intent: 'add',
			config: {} as never,
			form: new WalletActionStepForm()
		};

		expect(builder.canOfferChangeWalletVersion()).toBe(true);
	});

	it('updates all mobile-automation steps with the same wallet and re-serializes with', () => {
		const oldVersion = EXTERNAL_VERSION;
		const newVersion = {
			id: 'v2',
			tag: '2.0',
			__canonified_path__: 'org/w-a/v2'
		} as unknown as WalletActionStepData['version'];

		const step1 = mobileStep(stepData(walletA, oldVersion), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const step2 = mobileStep(stepData(walletA, oldVersion), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const debugStep: EnrichedStep = [{ use: 'debug' }, {} as never];

		const original = [step1, step2, debugStep];
		expect(getBulkWalletVersionContext(original)).not.toBeNull();

		const builder = new StepsBuilder({
			steps: original,
			yamlPreview: () => VALID_YAML
		});
		const keysBefore = [...builder.stepKeys];

		builder.applyBulkWalletVersion(newVersion);

		const result = builder.steps;
		expect(builder.stepKeys).toEqual(keysBefore);
		expect(result[0]![1]).toMatchObject({ version: newVersion });
		expect(result[1]![1]).toMatchObject({ version: newVersion });
		expect((result[0]![0] as MobileAutomationStep).with).toEqual({
			action_id: 'org/w-a/action',
			version_id: 'org/w-a/v2'
		});
		expect((result[1]![0] as MobileAutomationStep).with).toEqual({
			action_id: 'org/w-a/action',
			version_id: 'org/w-a/v2'
		});
		expect(result[2]).toBe(debugStep);
	});

	it('updates the open wallet-action form for the same wallet', () => {
		const oldVersion = EXTERNAL_VERSION;
		const newVersion = {
			id: 'v2',
			tag: '2.0',
			__canonified_path__: 'org/w-a/v2'
		} as unknown as WalletActionStepData['version'];
		const step = mobileStep(stepData(walletA, oldVersion), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const builder = new StepsBuilder({
			steps: [step],
			yamlPreview: () => VALID_YAML
		});
		const form = new WalletActionStepForm();
		form.data = stepData(walletA, oldVersion);
		(builder as unknown as BuilderInternal).state.mode = {
			id: 'form',
			intent: 'edit',
			stepIndex: 0,
			config: {} as never,
			form
		};

		builder.applyBulkWalletVersion(newVersion);

		expect(form.data.version).toBe(newVersion);
		expect(builder.steps[0]![1]).toMatchObject({ version: newVersion });
	});

	it('does not apply bulk version when mobile steps use different wallets', () => {
		const walletAStep = mobileStep(stepData(walletA, EXTERNAL_VERSION), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const otherWallet = mobileStep(stepData(walletB, EXTERNAL_VERSION), {
			action_id: 'org/w-b/action',
			version_id: EXTERNAL_VERSION
		});
		const steps = [walletAStep, otherWallet];

		expect(getBulkWalletVersionContext(steps)).toBeNull();

		const builder = new StepsBuilder({
			steps,
			yamlPreview: () => VALID_YAML
		});

		builder.applyBulkWalletVersion({
			id: 'v2',
			tag: '2.0',
			__canonified_path__: 'org/w-a/v2'
		} as never);

		expect(builder.steps).toBe(steps);
	});

	it('excludes inline wallet-action steps from Matching mobile steps', () => {
		const stored = mobileStep(stepData(walletA, EXTERNAL_VERSION), {
			action_id: 'org/w-a/action',
			version_id: EXTERNAL_VERSION
		});
		const inline: WalletActionStepData = {
			kind: 'inline',
			actionCode: 'appId: x\n---\n- tapOn: Share\n',
			version: EXTERNAL_VERSION,
			device: GLOBAL_DEVICE
		};
		const inlineStep = mobileStep(inline, {
			action_code: inline.actionCode,
			version_id: EXTERNAL_VERSION
		});

		expect(getBulkWalletVersionContext([stored, inlineStep])).toBeNull();
		expect(isChangeWalletVersionAvailable([stored, inlineStep], { locked: true })).toBe(false);
	});
});
