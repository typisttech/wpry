import assert from 'node:assert/strict';
import { copyFileSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { PLAYGROUND, VERSIONS, playground, prepared, proposal, work } from './playground.mjs';

const runtime = JSON.parse(readFileSync(prepared));
if (!proposal) assert.equal(runtime.version, PLAYGROUND, 'Run prepare again');
const cases = resolve(process.argv[2]);
const tests = JSON.parse(readFileSync(0));
copyFileSync('oracle.php', `${cases}/oracle.php`);
const steps = tests.map(({ id, kind, filename }) => ({
    step: 'runPHP',
    code: `<?php $kind='${kind}'; $case='${id}'; $filename='${filename}'; require '/cases/oracle.php';`,
}));

writeFileSync(`${work}/blueprint.json`, JSON.stringify({ steps }));
process.env.npm_config_offline = 'true';
playground(runtime, '--wordpress-install-mode=install-from-existing-files-if-needed', `--mount=${cases}:/cases`);

let versions;
for (const { id } of tests) {
    const folder = `${cases}/${id}`;
    const wp = JSON.parse(readFileSync(`${folder}/result.json`));
    versions ??= proposal ? wp.versions : VERSIONS;
    assert.deepEqual(wp.versions, versions, id);
}

if (proposal && (runtime.version !== PLAYGROUND || !isDeepStrictEqual(versions, VERSIONS))) {
    writeFileSync(`${work}/proposal.md`, [
        'Verified upgrade candidate for `conformance/playground.mjs`', '',
        `    export const PLAYGROUND = '${runtime.version}';`,
        `    export const VERSIONS = ${JSON.stringify(versions)};`, '',
    ].join('\n'));
}
