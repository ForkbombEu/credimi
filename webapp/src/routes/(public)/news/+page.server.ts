// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getEditorialNews } from '$lib/content/pages.server';
import { staticPages } from '$lib/seo';

export const load = async () => ({ news: await getEditorialNews(), seo: staticPages['/news'] });
