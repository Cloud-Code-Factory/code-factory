#!/usr/bin/env node
// The dependency licence check (make licenses): lists the licence of everything that ships with code-factory,
// and flags those the maintainer has to look at, as the repo is FSL-1.1-ALv2 (LICENSE). What ships: the Go modules
// linked into the code-factory binary (macOS and Linux builds), and the npm production dependencies of the web console
// (bundled into the binary) and the site (built into its pages). The plugin has none. Dev dependencies are left out.
// A copyleft licence (GPL, LGPL, AGPL, SSPL, EUPL) or one it can't tell is flagged, and the run exits 1: it reports,
// the maintainer decides; an SPDX expression is flagged only when no choice it offers avoids those. Go modules'
// licences are read from their licence files by their wording; npm's from the lockfile's license (or licenses) field.
import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const copyleft = /\b(A?GPL|LGPL|SSPL|EUPL)\b/i;

// A licence file's name: LICENSE, LICENCE, COPYING or UNLICENSE, with a licence's name after it and a text extension
// (LICENSE-MIT, LICENSE-APACHE-2.0, COPYING.LESSER, LICENSE.md); not license.go, which is code.
const licenseName = /^(un)?(licen[cs]e|copying)([-._](mit|apache[-.0-9]*|bsd|isc|lesser|lgpl|gpl|mpl))?(\.(md|txt|rst))?$/i;

// licenseFile is the text of dir's licence files, the plainest name first (LICENSE before LICENSE-MIT), or null when
// it has none or dir is empty: go list gives no Dir for a module that isn't in the module cache.
function licenseFile(dir) {
	if (!dir) return null;
	let names;
	try {
		names = readdirSync(dir);
	} catch {
		return null;
	}
	const found = names.filter((f) => licenseName.test(f)).sort((a, b) => a.length - b.length || a.localeCompare(b));
	return found.length ? found.map((f) => readFileSync(join(dir, f), "utf8")).join("\n") : null;
}

// classify names a licence from its text's wording.
function classify(text) {
	if (text == null) return "unknown";
	if (/GNU AFFERO GENERAL PUBLIC/i.test(text)) return "AGPL";
	if (/GNU LESSER GENERAL PUBLIC/i.test(text)) return "LGPL";
	if (/GNU GENERAL PUBLIC/i.test(text)) return "GPL";
	if (/Mozilla Public License/i.test(text)) return "MPL-2.0";
	if (/Apache License/i.test(text)) return "Apache-2.0";
	if (/Permission is hereby granted, free of charge/i.test(text)) return "MIT";
	if (/Redistribution and use in source and binary forms/i.test(text)) return "BSD";
	if (/Permission to use, copy, modify, and(\/or)? distribute this software/i.test(text)) return "ISC";
	if (/This is free and unencumbered software released into the public domain/i.test(text)) return "Unlicense";
	return "unknown";
}

// npmLicense is a lockfile entry's licence as an SPDX expression: the license field as a string or as the old object
// form ({type}), or the legacy licenses array (any of them may be taken, so they're joined with OR).
export function npmLicense(pkg) {
	const name = (l) => (typeof l === "string" ? l : typeof l?.type === "string" ? l.type : null);
	if (pkg.license != null) return name(pkg.license) ?? "unknown";
	if (Array.isArray(pkg.licenses)) {
		const all = pkg.licenses.map(name);
		if (all.length && all.every(Boolean)) return all.length === 1 ? all[0] : `(${all.join(" OR ")})`;
	}
	return "unknown";
}

// acceptable says whether an SPDX expression can be taken under a licence that isn't flagged: an OR needs one side
// acceptable, an AND (and a WITH exception, which only adds) every side. A word it can't read counts as unknown.
export function acceptable(expr) {
	const tokens = String(expr).match(/\(|\)|[^\s()]+/g) ?? [];
	let i = 0;
	const term = () => {
		const t = tokens[i++];
		if (t === "(") {
			const v = or();
			if (tokens[i++] !== ")") return false;
			return v;
		}
		if (t == null || /^(AND|OR|WITH|\))$/i.test(t)) return false;
		const ok = !/^(unknown|UNLICENSED)$/i.test(t) && !copyleft.test(t);
		while (/^WITH$/i.test(tokens[i] ?? "")) i += 2; // an exception only adds permissions
		return ok;
	};
	const and = () => {
		let v = term();
		while (/^AND$/i.test(tokens[i] ?? "")) {
			i++;
			v = term() && v;
		}
		return v;
	};
	const or = () => {
		let v = and();
		while (/^OR$/i.test(tokens[i] ?? "")) {
			i++;
			v = and() || v;
		}
		return v;
	};
	const v = or();
	return i === tokens.length && v;
}

// check lists the licences of goModules ({path, dir}) and of each npm lockfile's production packages (npmLocks: a
// lockfile per project name), and which of them are flagged.
export function check({ goModules, npmLocks }) {
	const rows = goModules.map((m) => ({ from: "go", name: m.path, license: classify(licenseFile(m.dir)) }));
	for (const [from, lock] of Object.entries(npmLocks)) {
		for (const [key, pkg] of Object.entries(lock.packages ?? {})) {
			if (key === "" || pkg.dev) continue;
			rows.push({ from, name: key.replace(/^.*node_modules\//, ""), license: npmLicense(pkg) });
		}
	}
	const flagged = rows.filter((r) => !acceptable(r.license));
	return { rows, flagged };
}

// goModules lists the modules linked into code-factory's macOS and Linux builds.
function goModules(repo) {
	const seen = new Map();
	for (const goos of ["darwin", "linux"]) {
		const out = execFileSync(
			"go",
			["list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/code-factory"],
			{ cwd: repo, env: { ...process.env, GOOS: goos }, encoding: "utf8" },
		);
		for (const line of out.split("\n").filter(Boolean)) {
			const [path, dir] = line.split("\t");
			seen.set(path, { path, dir });
		}
	}
	return [...seen.values()].sort((a, b) => a.path.localeCompare(b.path));
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
	const repo = join(dirname(fileURLToPath(import.meta.url)), "..");
	const npmLocks = Object.fromEntries(
		["web", "site"].map((p) => [p, JSON.parse(readFileSync(join(repo, p, "package-lock.json"), "utf8"))]),
	);
	const { rows, flagged } = check({ goModules: goModules(repo), npmLocks });
	const counts = new Map();
	for (const r of rows) counts.set(`${r.from}\t${r.license}`, (counts.get(`${r.from}\t${r.license}`) ?? 0) + 1);
	console.log("Licences of what ships (from, licence, packages):");
	for (const [k, n] of [...counts].sort()) console.log(`  ${k.replace("\t", "  ")}  ${n}`);
	if (flagged.length) {
		console.log(`\nFlagged for the maintainer (copyleft or unknown), ${flagged.length}:`);
		for (const r of flagged) console.log(`  ${r.from}  ${r.name}  ${r.license}`);
		process.exit(1);
	}
	console.log("\nNothing flagged.");
}
