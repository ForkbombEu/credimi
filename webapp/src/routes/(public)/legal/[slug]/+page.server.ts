// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { error } from '@sveltejs/kit';
import { getLegalPage } from '$lib/content/legal.server';

import type { PageServerLoad } from './$types';

export const load = (({ params }) => {
	const page = getLegalPage(params.slug);
	if (!page) error(404);
	return page;
}) satisfies PageServerLoad;
