// Test for the issue templates (.github/ISSUE_TEMPLATE, make test-packaging). A template's labels are applied
// for whoever files the issue, strangers included, so each applies needs-triage and at most one category, never a
// label that starts work (ready-for-agent would let a stranger start a dispatched session). Blank issues are off, so
// every issue comes through a template.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const dir = join(dirname(fileURLToPath(import.meta.url)), "..", ".github", "ISSUE_TEMPLATE");
const categories = ["bug", "enhancement", "documentation", "question"];

// labels reads a template's top-level labels: a flow list ([a, b]), a block list, or one label.
function labels(text) {
	const lines = text.split("\n");
	const i = lines.findIndex((l) => /^labels:/.test(l));
	if (i < 0) return [];
	const rest = lines[i].replace(/^labels:\s*/, "").trim();
	const unquote = (s) => s.trim().replace(/^["']|["']$/g, "");
	if (rest.startsWith("[")) return rest.slice(1, -1).split(",").map(unquote).filter(Boolean);
	if (rest) return [unquote(rest)];
	const out = [];
	for (const l of lines.slice(i + 1)) {
		const m = /^\s+-\s+(.*)$/.exec(l);
		if (!m) break;
		out.push(unquote(m[1]));
	}
	return out;
}

test("there are bug and feature templates", () => {
	const names = readdirSync(dir);
	assert.ok(names.some((n) => /^bug\.ya?ml$/.test(n)), names.join(" "));
	assert.ok(names.some((n) => /^feature\.ya?ml$/.test(n)), names.join(" "));
});

test("each template applies needs-triage and at most one category, nothing else", () => {
	for (const name of readdirSync(dir).filter((n) => /\.(ya?ml|md)$/.test(n) && !/^config\.ya?ml$/.test(n))) {
		const got = labels(readFileSync(join(dir, name), "utf8"));
		assert.ok(got.includes("needs-triage"), `${name} doesn't apply needs-triage: ${got}`);
		const others = got.filter((l) => l !== "needs-triage");
		assert.ok(others.length <= 1 && others.every((l) => categories.includes(l)), `${name} applies ${got}`);
	}
});

test("blank issues are off", () => {
	const config = readFileSync(join(dir, "config.yml"), "utf8");
	assert.match(config, /^blank_issues_enabled:\s*false\s*$/m);
});
