// Test for licenses.mjs (make test-packaging): the dependency licence check reads each shipped Go module's licence
// file and each npm production dependency's lockfile entry, and flags copyleft and unknown licences for the maintainer.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { acceptable, check, npmLicense } from "./licenses.mjs";

function goModule(root, name, file, text) {
	const dir = join(root, name);
	mkdirSync(dir, { recursive: true });
	if (file) writeFileSync(join(dir, file), text);
	return { path: name, dir };
}

test("names the Go modules' licences from their licence files and flags copyleft and unknown ones", () => {
	const root = mkdtempSync(join(tmpdir(), "licenses-test-"));
	try {
		const mods = [
			goModule(root, "a", "LICENSE", "                Apache License\n          Version 2.0, January 2004\n"),
			goModule(root, "b", "LICENSE.md", "MIT License\n\nPermission is hereby granted, free of charge, to any person"),
			goModule(root, "c", "LICENSE", "Copyright 2009 The Go Authors.\n\nRedistribution and use in source and binary forms, with or without"),
			goModule(root, "d", "COPYING", "GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007"),
			goModule(root, "e", null),
		];
		const { rows, flagged } = check({ goModules: mods, npmLocks: {} });
		assert.deepEqual(
			rows.map((r) => [r.name, r.license]),
			[["a", "Apache-2.0"], ["b", "MIT"], ["c", "BSD"], ["d", "GPL"], ["e", "unknown"]],
		);
		assert.deepEqual(flagged.map((r) => r.name), ["d", "e"]);
	} finally {
		rmSync(root, { recursive: true, force: true });
	}
});

test("reads npm production dependencies from a lockfile, leaving dev ones out", () => {
	const lock = {
		packages: {
			"": { name: "web" },
			"node_modules/react": { license: "MIT" },
			"node_modules/vitest": { license: "MIT", dev: true },
			"node_modules/@img/sharp-libvips-linux-x64": { license: "LGPL-3.0-or-later", optional: true },
			"node_modules/lightningcss": { license: "MPL-2.0" },
			"node_modules/x/node_modules/nolicence": {},
		},
	};
	const { rows, flagged } = check({ goModules: [], npmLocks: { web: lock } });
	assert.deepEqual(
		rows.map((r) => [r.from, r.name, r.license]),
		[
			["web", "react", "MIT"],
			["web", "@img/sharp-libvips-linux-x64", "LGPL-3.0-or-later"],
			["web", "lightningcss", "MPL-2.0"],
			["web", "nolicence", "unknown"],
		],
	);
	assert.deepEqual(flagged.map((r) => r.name), ["@img/sharp-libvips-linux-x64", "nolicence"]);
});

test("finds licence files under their other names, and reads a module with no Dir as unknown", () => {
	const root = mkdtempSync(join(tmpdir(), "licenses-test-"));
	try {
		const mit = "Permission is hereby granted, free of charge, to any person";
		const mods = [
			goModule(root, "dual", "LICENSE-MIT", mit),
			goModule(root, "apache", "LICENSE-APACHE", "Apache License\nVersion 2.0"),
			goModule(root, "lesser", "COPYING.LESSER", "GNU LESSER GENERAL PUBLIC LICENSE"),
			goModule(root, "unlicense", "UNLICENSE", "This is free and unencumbered software released into the public domain."),
			goModule(root, "code", "license.go", "package license // GNU GENERAL PUBLIC LICENSE"),
			{ path: "notcached", dir: "" },
			{ path: "gone", dir: join(root, "no-such-dir") },
		];
		writeFileSync(join(root, "dual", "LICENSE-APACHE"), "Apache License\nVersion 2.0");
		const { rows, flagged } = check({ goModules: mods, npmLocks: {} });
		assert.deepEqual(
			rows.map((r) => [r.name, r.license]),
			[
				["dual", "Apache-2.0"],
				["apache", "Apache-2.0"],
				["lesser", "LGPL"],
				["unlicense", "Unlicense"],
				["code", "unknown"],
				["notcached", "unknown"],
				["gone", "unknown"],
			],
		);
		assert.deepEqual(flagged.map((r) => r.name), ["lesser", "code", "notcached", "gone"]);
	} finally {
		rmSync(root, { recursive: true, force: true });
	}
});

test("reads npm's object-form and legacy licenses fields, and takes an SPDX OR when any choice is permissive", () => {
	assert.equal(npmLicense({ license: { type: "GPL-3.0" } }), "GPL-3.0");
	assert.equal(npmLicense({ licenses: [{ type: "MIT" }, { type: "GPL-2.0" }] }), "(MIT OR GPL-2.0)");
	assert.equal(npmLicense({ licenses: [{ type: "BSD-3-Clause" }] }), "BSD-3-Clause");
	assert.equal(npmLicense({ license: { url: "x" } }), "unknown");
	assert.equal(npmLicense({}), "unknown");

	assert.equal(acceptable("MIT"), true);
	assert.equal(acceptable("(MIT OR GPL-3.0)"), true);
	assert.equal(acceptable("GPL-3.0 OR LGPL-2.1"), false);
	assert.equal(acceptable("MIT AND GPL-3.0"), false);
	assert.equal(acceptable("(MIT AND BSD-3-Clause) OR GPL-2.0"), true);
	assert.equal(acceptable("Apache-2.0 WITH LLVM-exception"), true);
	assert.equal(acceptable("GPL-2.0 WITH Classpath-exception-2.0"), false);
	assert.equal(acceptable("unknown"), false);
	assert.equal(acceptable("UNLICENSED"), false);
	assert.equal(acceptable("SEE LICENSE IN LICENSE.txt"), false);
	assert.equal(acceptable("(MIT"), false);

	const lock = {
		packages: {
			"node_modules/objgpl": { license: { type: "GPL-3.0" } },
			"node_modules/dualmit": { license: "(MIT OR GPL-3.0)" },
			"node_modules/legacy": { licenses: [{ type: "MIT" }, { type: "Apache-2.0" }] },
		},
	};
	const { flagged } = check({ goModules: [], npmLocks: { web: lock } });
	assert.deepEqual(flagged.map((r) => r.name), ["objgpl"]);
});
