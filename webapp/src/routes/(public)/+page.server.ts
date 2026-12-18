// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getEditorialNews } from '$lib/content/pages.server';

export const load = async () => ({ news: (await getEditorialNews()).slice(0, 3) });
