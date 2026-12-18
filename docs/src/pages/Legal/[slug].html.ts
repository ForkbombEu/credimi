// SPDX-FileCopyrightText: 2026 Forkbomb BV
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { APIRoute } from "astro";

// A configured redirect would emit <slug>.html/index.html instead of the original file.
export function getStaticPaths() {
    return ["privacy-policy", "terms-and-conditions"].map((slug) => ({ params: { slug } }));
}

export const GET: APIRoute = ({ params, redirect }) =>
    redirect(`https://credimi.io/legal/${params.slug}`, 301);
