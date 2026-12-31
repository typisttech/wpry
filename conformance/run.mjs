import assert from 'node:assert/strict';
import { copyFileSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { PLAYGROUND, VERSIONS, playground, prepared, work } from './playground.mjs';

const runtime = JSON.parse(readFileSync(prepared));
assert.equal(runtime.version, PLAYGROUND, 'Run prepare again');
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

for (const { id } of tests) {
    const wp = JSON.parse(readFileSync(`${cases}/${id}/result.json`));
    assert.deepEqual(wp.versions, VERSIONS, id);
}
