// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { PipelineStep, PipelineStepByType } from '$lib/pipeline/types';
import type { Renderable } from '$lib/renderable';
import type { SelectedVersion } from '$pipeline-form/execution-target/types.js';
import type { EnrichedFollowUp } from '$pipeline-form/functions.js';
import type { EnrichedStep } from '$pipeline-form/shared/enriched-step.js';

import { confirm } from '$lib/layout/global-confirm.svelte';
import { StateManager } from '$lib/state-manager/state-manager';
import { showPipelineFormError } from '$pipeline-form/errors.js';
import { resolveExecutionTarget } from '$pipeline-form/execution-target/index.js';
import * as pipelinestep from '$pipeline-form/steps';
import { headlessWalletUsesPreviousStep } from '$pipeline-form/steps/headless-wallet/index.js';
import {
	applyWalletActionStepVersion,
	walletActionStepConfig
} from '$pipeline-form/steps/wallet-action/index.js';
import { isError } from 'effect/Predicate';
import { cloneDeep } from 'lodash';

import type { GenericRecord } from '@/utils/types';

import { m } from '@/i18n';

import type { ActiveUnit } from './scroll-follow/active-unit.js';

import {
	getBulkWalletVersionContext,
	isChangeWalletVersionAvailable
} from './_partials/bulk-wallet-version-context.js';
import { getStepData, isStepEditable } from './cards/utils.js';
import { isExecutionTargetLocked } from './execution-target-lock.js';
import { editingUnit, isInCardEdit } from './in-card/in-card-edit.js';
import { InlineManualEditor } from './inline-manual-editor.svelte.js';
import Component from './steps-builder.svelte';

type Props = {
	steps: EnrichedStep[];
	followUps?: EnrichedFollowUp[];
	yamlPreview: () => string;
	isSavedManualPipeline?: boolean;
};

type FormSection = 'steps' | 'follow-ups';

type BuilderMode =
	| { id: 'idle' }
	| {
			id: 'form';
			intent: pipelinestep.FormIntent;
			stepIndex?: number;
			section?: FormSection;
			config: pipelinestep.AnyConfig;
			form: pipelinestep.Form;
	  }
	| { id: 'manual'; editor: InlineManualEditor };

type State = {
	steps: EnrichedStep[];
	followUps: EnrichedFollowUp[];
	/** Stable UI keys for `{#each}` — survive mutative applyEdit; move with reorder/delete. */
	stepKeys: string[];
	followUpKeys: string[];
	mode: BuilderMode;
	manualLocked: boolean;
};

function newCardKey(): string {
	return crypto.randomUUID();
}

function cardKeysFor(count: number): string[] {
	return Array.from({ length: count }, () => newCardKey());
}

type CreatedCardRef = {
	section: 'steps' | 'follow-ups';
	index: number;
	token: number;
};

/** Builder-state marker for "linked to the previous step"; `createPipelineYaml` rewrites it to the real id. */
export const LINK_TO_PREVIOUS = 'previous-step';

type LinkableStep = Exclude<PipelineStep, { use: 'debug' | 'child-pipeline' }>;

/** Step types the backend refuses inside a linked block (`ValidateLinkedSteps`). */
const UNLINKABLE_USES: Partial<Record<PipelineStep['use'], true>> = {
	debug: true,
	'child-pipeline': true,
	'fcaf-validation': true,
	'conformance-check': true
};

function isLinkableStep(step: PipelineStep): step is LinkableStep {
	return !UNLINKABLE_USES[step.use];
}

function capturePredecessors(state: State): Map<string, string | undefined> {
	return new Map(state.stepKeys.map((key, i) => [key, state.stepKeys[i - 1]]));
}

/** Drop `linked_to` from every step whose previous step changed. */
function clearBrokenLinks(state: State, predecessors: Map<string, string | undefined>) {
	state.stepKeys.forEach((key, i) => {
		if (state.stepKeys[i - 1] === predecessors.get(key)) return;
		const step = state.steps[i];
		if (step && 'linked_to' in step[0]) delete step[0].linked_to;
	});
}

/** Linked steps must share `continue_on_error` (`ValidateLinkedSteps`): set it on the whole chain of `index`. */
function setChainContinueOnError(state: State, index: number, continueOnError: boolean) {
	const isLinked = (i: number) => {
		const step = state.steps[i]?.[0];
		return Boolean(step && 'linked_to' in step && step.linked_to);
	};
	let start = index;
	while (start > 0 && isLinked(start)) start--;
	let end = index;
	while (end + 1 < state.steps.length && isLinked(end + 1)) end++;
	for (let i = start; i <= end; i++) {
		const step = state.steps[i]?.[0];
		if (step && step.use !== 'debug') step.continue_on_error = continueOnError;
	}
}

export class StepsBuilder implements Renderable<StepsBuilder> {
	readonly Component = Component;

	private state = $state<State>({
		steps: [],
		followUps: [],
		stepKeys: [],
		followUpKeys: [],
		mode: { id: 'idle' },
		manualLocked: false
	});

	private stateManager = new StateManager(
		() => this.state,
		(state) => (this.state = state)
	);

	private formEffectCleanup: (() => void) | null = null;

	changeWalletVersionDialogOpen = $state(false);

	/** View-bound scroll-follow hooks (reveal / edit-focus). Not product state. */
	#composerScroll: {
		onRevealStep?: (index: number) => void;
		onEditFocus?: (unit: ActiveUnit) => void;
	} = {};

	createdCard = $state<CreatedCardRef | null>(null);

	private createdCardToken = 0;

	constructor(private props: Props) {
		const steps = props.steps;
		const followUps = props.followUps ?? [];
		this.state.steps = steps;
		this.state.followUps = followUps;
		this.state.stepKeys = cardKeysFor(steps.length);
		this.state.followUpKeys = cardKeysFor(followUps.length);
	}

	/**
	 * Bind Pipeline Composer scroll-follow side effects without a mailbox `$state`.
	 * Pass `{}` on teardown.
	 */
	bindComposerScroll(handlers: {
		onRevealStep?: (index: number) => void;
		onEditFocus?: (unit: ActiveUnit) => void;
	}) {
		this.#composerScroll = handlers;
	}

	#requestReveal(index: number) {
		this.#composerScroll.onRevealStep?.(index);
	}

	#requestEditFocus(unit: ActiveUnit) {
		this.#composerScroll.onEditFocus?.(unit);
	}

	get mode() {
		return this.state.mode;
	}

	get steps() {
		return this.state.steps;
	}

	get followUps() {
		return this.state.followUps;
	}

	get stepKeys() {
		return this.state.stepKeys;
	}

	get followUpKeys() {
		return this.state.followUpKeys;
	}

	executionTarget = $derived(resolveExecutionTarget(this.state.steps));

	readonly yamlPreview = $derived.by(() => {
		try {
			return this.props.yamlPreview();
		} catch (e) {
			showPipelineFormError(e);
			return '';
		}
	});

	get isInCardEdit() {
		return isInCardEdit(this.state.mode);
	}

	get editingUnit(): ActiveUnit | null {
		return editingUnit(this.state.mode);
	}

	get isManualMode() {
		return this.state.mode.id === 'manual';
	}

	get isFormMode() {
		return this.state.mode.id === 'form';
	}

	get isManualLocked() {
		return this.state.manualLocked;
	}

	get isSavedManualPipeline() {
		return this.props.isSavedManualPipeline === true;
	}

	undo() {
		this.stateManager.undo();
	}

	redo() {
		this.stateManager.redo();
	}

	initAddStep(type: string) {
		if (this.state.mode.id === 'form') {
			this.exitFormState();
		}
		const config = pipelinestep.getConfigByType(type as PipelineStep['use']);
		if (!config) return;
		this.openForm('add', config, {});
	}

	initEditStep(index: number) {
		if (this.state.mode.id === 'form') {
			this.exitFormState();
		}
		const step = this.state.steps[index];
		if (!step || !isStepEditable(step)) return;
		const config = pipelinestep.getConfigByType(step[0].use);
		const data = getStepData(step);
		if (!config || !data) return;
		this.openForm('edit', config, { initial: data, stepIndex: index, section: 'steps' });
		this.#requestEditFocus({ section: 'steps', index });
	}

	initEditFollowUp(index: number) {
		if (this.state.mode.id === 'form') {
			this.exitFormState();
		}
		const followUp = this.state.followUps[index];
		if (!followUp) return;
		const step = followUp.step;
		if (!isStepEditable(step)) return;
		const config = pipelinestep.getConfigByType(step[0].use);
		const data = getStepData(step);
		if (!config || !data) return;
		this.openForm('edit', config, { initial: data, stepIndex: index, section: 'follow-ups' });
		this.#requestEditFocus({ section: 'follow-ups', index });
	}

	private openForm(
		intent: pipelinestep.FormIntent,
		config: pipelinestep.AnyConfig,
		opts: { initial?: GenericRecord; stepIndex?: number; section?: FormSection }
	) {
		this.stateManager.run((state) => {
			const effectCleanup = $effect.root(() => {
				let form: pipelinestep.Form;
				try {
					form = config.initForm({
						intent,
						initial: opts.initial as never,
						openStep: (type) => this.initAddStep(type),
						getExecutionTarget: () => this.executionTarget,
						isExecutionTargetLocked: () =>
							isExecutionTargetLocked({
								intent,
								steps: this.state.steps,
								target: this.executionTarget
							}),
						canChangeWalletVersion: () => this.canOfferChangeWalletVersion(),
						requestChangeWalletVersion: () => this.openChangeWalletVersion()
					});
				} catch (e) {
					showPipelineFormError(e);
					return;
				}
				form.onSubmit((formData) => {
					try {
						this.stateManager.run((inner) => {
							if (inner.mode.id !== 'form') return;

							if (inner.mode.intent === 'add') {
								if (!this.placeNewStep(inner, config, formData, 'steps')) return;
								this.#requestReveal(inner.steps.length - 1);
							} else {
								const editIndex = inner.mode.stepIndex;
								if (editIndex === undefined) return;

								const applied =
									inner.mode.section === 'follow-ups'
										? this.applyEditFollowUp(inner, config, formData, editIndex)
										: this.applyEditStep(inner, config, formData, editIndex);
								if (!applied) return;
							}

							inner.mode = { id: 'idle' };
						});
						this.disposeFormEffect();
					} catch (e) {
						showPipelineFormError(e);
					}
				});
				state.mode = {
					id: 'form',
					intent,
					stepIndex: opts.stepIndex,
					section: opts.section,
					config,
					form
				};
			});
			this.formEffectCleanup = effectCleanup;
		});
	}

	private createStep(config: pipelinestep.AnyConfig, formData: unknown): PipelineStep {
		return {
			use: config.use as never,
			id: '',
			continue_on_error: false,
			with: config.serialize(formData)
		};
	}

	private isFollowUpUse(use: string) {
		return use === 'email' || use === 'http-request';
	}

	private placeNewStep(
		state: State,
		config: pipelinestep.AnyConfig,
		formData: unknown,
		section: FormSection
	): boolean {
		const step = this.createStep(config, formData);
		if (section === 'follow-ups') {
			if (!this.isFollowUpUse(step.use)) return false;
			state.followUps.push({
				step: [step, formData as GenericRecord],
				condition: 'always'
			});
			state.followUpKeys.push(newCardKey());
			this.markCreatedCard('follow-ups', state.followUps.length - 1);
			return true;
		}

		const previousStep = state.steps.at(-1)?.[0];
		const previous = previousStep?.use;
		// Wallet steps consuming a deeplink are linked by default to the deeplink step before them.
		const mobileConsumesPrevious =
			step.use === 'mobile-automation' &&
			'parameters' in step.with &&
			Boolean(step.with.parameters?.deeplink) &&
			(previous === 'credential-offer' || previous === 'use-case-verification-deeplink');
		const headlessConsumesPrevious =
			step.use === 'credimi-headless-wallet' &&
			headlessWalletUsesPreviousStep(step.with, previous);
		if (mobileConsumesPrevious || headlessConsumesPrevious) {
			step.linked_to = LINK_TO_PREVIOUS;
			step.continue_on_error = Boolean(
				previousStep &&
				'continue_on_error' in previousStep &&
				previousStep.continue_on_error
			);
		}
		state.steps.push([step, formData as GenericRecord]);
		state.stepKeys.push(newCardKey());
		this.markCreatedCard('steps', state.steps.length - 1);
		return true;
	}

	private applyEditStep(
		state: State,
		config: pipelinestep.AnyConfig,
		formData: unknown,
		index: number
	): boolean {
		const tuple = state.steps[index];
		if (!tuple || tuple[0].use === 'debug') return false;
		tuple[0].with = config.serialize(formData);
		tuple[1] = formData as GenericRecord;
		return true;
	}

	private applyEditFollowUp(
		state: State,
		config: pipelinestep.AnyConfig,
		formData: unknown,
		index: number
	): boolean {
		const followUp = state.followUps[index];
		if (!followUp) return false;
		const [pipelineStep] = followUp.step;
		if (pipelineStep.use === 'debug') return false;
		pipelineStep.with = config.serialize(formData);
		followUp.step[1] = formData as GenericRecord;
		return true;
	}

	isFollowUpEligibleForm() {
		const mode = this.state.mode;
		return mode.id === 'form' && mode.intent === 'add' && this.isFollowUpUse(mode.config.use);
	}

	addAsFollowUp() {
		if (this.state.mode.id !== 'form' || this.state.mode.intent !== 'add') return;
		const { config, form } = this.state.mode;
		if (!this.isFollowUpUse(config.use)) return;

		try {
			const formData = form.getSubmitData();
			if (formData === undefined) return;

			this.stateManager.run((inner) => {
				if (inner.mode.id !== 'form' || inner.mode.intent !== 'add') return;
				if (!this.placeNewStep(inner, config, formData, 'follow-ups')) return;
				inner.mode = { id: 'idle' };
			});
			this.disposeFormEffect();
		} catch (e) {
			showPipelineFormError(e);
		}
	}

	private markCreatedCard(section: CreatedCardRef['section'], index: number) {
		this.createdCard = { section, index, token: ++this.createdCardToken };
	}

	addDebugStep() {
		this.stateManager.run((state) => {
			state.steps.push([{ use: 'debug' }, {}]);
			state.stepKeys.push(newCardKey());
			this.markCreatedCard('steps', state.steps.length - 1);
		});
		this.#requestReveal(this.steps.length - 1);
	}

	deleteStep(index: number) {
		if (this.isFormMode) return;
		this.stateManager.run((state) => {
			const predecessors = capturePredecessors(state);
			state.steps.splice(index, 1);
			state.stepKeys.splice(index, 1);
			clearBrokenLinks(state, predecessors);
		});
	}

	deleteFollowUp(index: number) {
		if (this.isFormMode) return;
		this.stateManager.run((state) => {
			state.followUps.splice(index, 1);
			state.followUpKeys.splice(index, 1);
		});
	}

	cloneStep(index: number) {
		if (this.isFormMode) return;
		let insertedAt: number | null = null;
		this.stateManager.run((state) => {
			const source = state.steps[index];
			if (!source) return;
			const [pipelineStep, formData] = cloneDeep(source);
			if (pipelineStep.use !== 'debug' && 'id' in pipelineStep) {
				pipelineStep.id = '';
			}
			const predecessors = capturePredecessors(state);
			state.steps.splice(index + 1, 0, [pipelineStep, formData]);
			state.stepKeys.splice(index + 1, 0, newCardKey());
			clearBrokenLinks(state, predecessors);
			insertedAt = index + 1;
			this.markCreatedCard('steps', insertedAt);
		});
		if (insertedAt != null) this.#requestReveal(insertedAt);
	}

	setContinueOnError(index: number, continueOnError: boolean) {
		this.stateManager.run((state) => {
			const step = state.steps[index];
			if (!step || step[0].use == 'debug') return;
			setChainContinueOnError(state, index, continueOnError);
		});
	}

	canLinkToPrevious(index: number): boolean {
		if (index <= 0) return false;
		const step = this.state.steps[index];
		const previous = this.state.steps[index - 1];
		if (!step || !previous) return false;
		return isLinkableStep(step[0]) && isLinkableStep(previous[0]);
	}

	setLinkedToPrevious(index: number, linked: boolean) {
		if (!this.canLinkToPrevious(index)) return;
		this.stateManager.run((state) => {
			const step = state.steps[index]?.[0];
			if (!step || !isLinkableStep(step)) return;
			if (linked) {
				step.linked_to = LINK_TO_PREVIOUS;
				const previous = state.steps[index - 1]?.[0];
				setChainContinueOnError(
					state,
					index,
					Boolean(
						previous && 'continue_on_error' in previous && previous.continue_on_error
					)
				);
			} else {
				delete step.linked_to;
			}
		});
	}

	setFollowUpCondition(index: number, condition: EnrichedFollowUp['condition']) {
		this.stateManager.run((state) => {
			const followUp = state.followUps[index];
			if (!followUp) return;
			followUp.condition = condition;
		});
	}

	exitFormState() {
		this.stateManager.run((state) => {
			if (state.mode.id !== 'form') return;
			state.mode = { id: 'idle' };
		});
		this.disposeFormEffect();
	}

	enterManualMode(initialYaml: string, options?: { locked?: boolean }) {
		if (this.state.mode.id === 'form') {
			this.exitFormState();
		}
		const editor = new InlineManualEditor(initialYaml);
		this.stateManager.run((state) => {
			state.mode = { id: 'manual', editor };
			state.manualLocked = options?.locked ?? false;
		});
		void editor.validateNow();
	}

	async exitManualMode(): Promise<boolean> {
		if (this.state.mode.id !== 'manual') return true;
		if (this.state.manualLocked) return true;

		const { editor } = this.state.mode;
		if (editor.isDirty) {
			const confirmed = await confirm({
				message:
					m.discard_manual_yaml_changes() +
					'\n' +
					m.Are_you_sure_you_want_to_exit_the_form(),
				destructive: true
			});
			if (!confirmed) return false;
		}
		editor.dispose();
		this.stateManager.run((state) => {
			state.mode = { id: 'idle' };
			state.manualLocked = false;
		});
		return true;
	}

	private disposeFormEffect() {
		this.formEffectCleanup?.();
		this.formEffectCleanup = null;
	}

	shiftStep(index: number, change: number) {
		if (this.isFormMode) return;
		this.stateManager.run((state) => {
			const indices = this.calculateShiftIndices(state, index, change);
			if (!indices) return;
			const predecessors = capturePredecessors(state);
			const [movedItem] = state.steps.splice(indices.index, 1);
			const [movedKey] = state.stepKeys.splice(indices.index, 1);
			state.steps.splice(indices.newIndex, 0, movedItem);
			state.stepKeys.splice(indices.newIndex, 0, movedKey);
			clearBrokenLinks(state, predecessors);
		});
	}

	canShiftStep(index: number, change: number) {
		return this.calculateShiftIndices(this.state, index, change) !== null;
	}

	private calculateShiftIndices(state: State, index: number, change: number) {
		const newIndex = index + change;
		if (newIndex < 0 || newIndex >= state.steps.length || newIndex === index) return null;
		return { index, newIndex };
	}

	canOfferChangeWalletVersion() {
		const mode = this.state.mode;
		const locked =
			mode.id === 'form' &&
			isExecutionTargetLocked({
				intent: mode.intent,
				steps: this.state.steps,
				target: this.executionTarget
			});
		return isChangeWalletVersionAvailable(this.state.steps, { locked });
	}

	openChangeWalletVersion() {
		this.changeWalletVersionDialogOpen = true;
	}

	applyBulkWalletVersion(version: SelectedVersion) {
		const ctx = getBulkWalletVersionContext(this.state.steps);
		if (!ctx) return;
		this.stateManager.run((state) => {
			const next = this.syncMobileStepVersions(state.steps, ctx.wallet.id, version);
			// Length-preserving map: keep stepKeys by index so cards do not remount.
			if (next.length !== state.stepKeys.length) {
				state.stepKeys = cardKeysFor(next.length);
			}
			state.steps = next;
			if (state.mode.id === 'form') {
				state.mode.form.applyBulkWalletVersion?.(ctx.wallet.id, version);
			}
		});
	}

	private syncMobileStepVersions(
		steps: EnrichedStep[],
		walletId: string,
		version: SelectedVersion
	): EnrichedStep[] {
		return steps.map((tuple) => {
			const [raw, data] = tuple;
			if (raw.use !== 'mobile-automation') return tuple;
			if (isError(data)) return tuple;

			const updated = applyWalletActionStepVersion(data, walletId, version);
			if (!updated) return tuple;

			const nextRaw = {
				...raw,
				with: walletActionStepConfig.serialize(updated)
			} as PipelineStepByType<'mobile-automation'>;

			return [nextRaw, updated as GenericRecord] as EnrichedStep;
		});
	}
}
