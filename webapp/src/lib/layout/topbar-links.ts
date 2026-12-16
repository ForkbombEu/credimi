// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import {
	BookOpenCheck,
	Earth,
	Network,
	QrCode,
	Search,
	ShieldCheck,
	TicketX,
	WalletCards
} from '@lucide/svelte';

import { m } from '@/i18n';

export const extraGroups = [
	{
		label: m.extras_debugging,
		tools: [
			{
				title: m.extra_test_issuer_verifier,
				description: m.extras_test_exchange,
				href: 'https://test-issuer-verifier.credimi.io/',
				icon: QrCode,
				iconClass: 'bg-blue-100 [&_rect]:fill-current'
			},
			{
				title: m.extra_headless_wallet,
				description: m.extras_headless_exchange,
				href: 'https://headless-wallet.credimi.io/',
				icon: WalletCards,
				iconClass: 'bg-purple-100'
			}
		]
	},
	{
		label: m.extras_analysis,
		tools: [
			{
				title: m.extra_issuer_verifier_inspector,
				description: m.extras_inspect_request,
				href: 'https://capture-issuer-verifier.credimi.io/',
				icon: Search,
				iconClass: 'bg-green-100'
			},
			{
				title: m.extra_trust_inspector,
				description: m.extras_check_lists,
				href: 'https://trust-inspector.credimi.io/',
				icon: ShieldCheck,
				iconClass: 'bg-amber-100'
			}
		]
	},
	{
		label: m.extras_infrastructure,
		tools: [
			{
				title: m.extra_lote,
				description: m.extras_publish_lists,
				href: 'https://lote.credimi.io/',
				icon: Network,
				iconClass: 'bg-orange-100'
			},
			{
				title: m.extra_token_status_list,
				description: m.extras_revoke,
				href: 'https://tsl.credimi.io/',
				icon: TicketX,
				iconClass: 'bg-red-100'
			},
			{
				title: m.extra_attestation_rulebook,
				description: m.extras_rules,
				href: 'https://attestbook.credimi.io/',
				icon: BookOpenCheck,
				iconClass: 'bg-teal-100'
			}
		]
	},
	{
		label: m.extras_standards,
		tools: [
			{
				title: m.extra_eudi_atlas,
				description: m.extras_trace_sources,
				href: 'https://atlas.credimi.io/',
				icon: Earth,
				iconClass: 'bg-secondary'
			}
		]
	}
];

export const extras = extraGroups.flatMap((group) => group.tools);
