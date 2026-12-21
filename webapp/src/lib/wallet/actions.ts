// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { WalletActionsCategoryOptions, WalletActionsResponse } from '@/pocketbase/types';

import { m } from '@/i18n';

//

export const categoryLabels: Record<WalletActionsCategoryOptions, string> = {
	onboarding: m.Onboarding(),
	'get-credential-generic': `${m.Get_credential()} (${m.Generic()})`,
	'get-credential-specific': `${m.Get_credential()}`,
	'verify-credential': m.Verify_credential(),
	other: m.Other(),
	'install-app': m.Install_app()
};

export function getCategoryLabel(action: WalletActionsResponse): string | undefined {
	return categoryLabels[action.category];
}

/**
 * Set by Credimi on actions the action author agent wrote; cleared when a person edits their code
 * by hand.
 */
type EnrichedWalletAction = WalletActionsResponse & { __agent_authored__?: boolean };

export function isAgentAuthored(action: WalletActionsResponse): boolean {
	return (action as EnrichedWalletAction).__agent_authored__ === true;
}
