import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { appendFileSync, copyFileSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { PLAYGROUND, VERSIONS, playground, prepared, proposal, work } from './playground.mjs';

const runtime = JSON.parse(readFileSync(prepared));
if (!proposal) assert.equal(runtime.version, PLAYGROUND, 'Run prepare again');
const cases = mkdtempSync(`${work}/cases-`);
const tests = JSON.parse(execFileSync('go', ['run', resolve('fixtures.go')], { cwd: cases }));
copyFileSync('oracle.php', `${cases}/oracle.php`);
const steps = tests.map(({ id, kind, filename }) => ({
    step: 'runPHP',
    code: `<?php $kind='${kind}'; $case='${id}'; $filename='${filename}'; require '/cases/oracle.php';`,
}));

writeFileSync(`${work}/blueprint.json`, JSON.stringify({ steps }));
process.env.npm_config_offline = 'true';
playground(runtime, '--wordpress-install-mode=install-from-existing-files-if-needed', `--mount=${cases}:/cases`);

let versions;
for (const { id, kind, filename, expected, path, fallback, known } of tests) {
    const folder = `${cases}/${id}`;
    const wp = JSON.parse(readFileSync(`${folder}/result.json`));
    versions ??= proposal ? wp.versions : VERSIONS;
    assert.deepEqual(wp, { versions, result: expected, fallback }, id);

    const proc = spawnSync(`${work}/wpry`, ['-parallel', '1', `${folder}/${filename}`]);
    if (proc.error) throw proc.error;
    const got = JSON.parse(proc.stdout);
    let result;
    if (proc.status === 0) {
        // The WordPress checker returns only the name and version to the runner.
        const { name, version = '' } = got[kind];
        result = { name, version };
    } else if (proc.status === 1 && got.error.endsWith('no header found')) result = 'missing';
    else if (proc.status === 1 && got.error.startsWith('invalid zip:')) result = 'invalid';
    else throw new Error(`${id}: ${proc.stdout}`);
    assert.deepEqual(result, known ?? wp.result, id);
    assert.equal(got.file, path, id);
    console.log(id, known ? 'known difference #285' : 'ok');
}

if (proposal && (runtime.version !== PLAYGROUND || !isDeepStrictEqual(versions, VERSIONS))) {
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, [
        'Verified upgrade candidate for `conformance/playground.mjs`', '',
        `    export const PLAYGROUND = '${runtime.version}';`,
        `    export const VERSIONS = ${JSON.stringify(versions)};`, '',
    ].join('\n'));
}
