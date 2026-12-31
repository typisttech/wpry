import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { appendFileSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { isDeepStrictEqual } from 'node:util';

const PLAYGROUND = '3.1.73';
const VERSIONS = ['7.2', '8.5.14', '1.9.2']; // WordPress, PHP, libzip
const proposal = process.env.GITHUB_EVENT_NAME === 'schedule';
const work = resolve('_artifacts');
const prepared = `${work}/prepared.json`;

function playground({ site, version }, ...args) {
    execFileSync('npx', [
        '-y', `@wp-playground/cli@${version}`, 'run-blueprint', '--php=8.5',
        `--mount-before-install=${site}:/wordpress`, '--blueprint=blueprint.json', ...args,
    ], { cwd: work, stdio: 'inherit' });
}

if (process.argv[2] === 'prepare') {
    mkdirSync(work, { recursive: true });
    execFileSync('go', ['build', '-o', `${work}/wpry`, '../cmd/wpry'], { stdio: 'inherit' });
    const site = mkdtempSync(`${work}/wordpress-`);
    const version = proposal
        ? execFileSync('npm', ['view', '@wp-playground/cli', 'version'], { encoding: 'utf8' }).trim()
        : PLAYGROUND;
    writeFileSync(`${work}/blueprint.json`, '{"steps":[]}');
    playground({ site, version }, proposal ? '--wp=latest' : `--wp=${VERSIONS[0]}`);
    writeFileSync(prepared, JSON.stringify({ site, version }));
    process.exit(0);
}

const runtime = JSON.parse(readFileSync(prepared));
if (!proposal) assert.equal(runtime.version, PLAYGROUND, 'Run prepare again');
const cases = mkdtempSync(`${work}/cases-`);
copyFileSync('oracle.php', `${cases}/oracle.php`);
const steps = [];
const tests = [];

for (const [kind, main] of [['plugin', 'main.php'], ['theme', 'style.css']]) {
    const first = { name: `First ${kind}`, version: '1.0' };
    const second = { name: `Second ${kind}`, version: '2.0' };
    const label = kind === 'plugin' ? 'Plugin' : 'Theme';
    const header = data => `/*\n${label} Name: ${data.name}\nVersion: ${data.version}\n*/\n`;

    function add(name, filename, expected, path, fallback = false, known) {
        const id = `${kind}-${name}`;
        const folder = `${cases}/${id}`;
        mkdirSync(folder);
        const code = `<?php $kind='${kind}'; $case='${id}'; $filename='${filename}'; require '/cases/oracle.php';`;
        steps.push({ step: 'runPHP', code });
        tests.push({ id, kind, folder, filename, expected, path, fallback, known });
        return `${folder}/${filename}`;
    }

    writeFileSync(add('file', 'custom.txt', first, 'custom.txt'), header(first));
    writeFileSync(add('missing', 'custom.txt', 'missing'), '/* Version: 1 */');
    const dir = add('dir', 'package', first, main);
    mkdirSync(dir);
    writeFileSync(`${dir}/${main}`, header(first));
    writeFileSync(`${dir}/${kind === 'plugin' ? 'z.php' : 'other.css'}`, header(second));
    writeFileSync(`${dir}/index.php`, '');

    const source = mkdtempSync(`${cases}/source-`);
    for (const [name, prefix] of [['flat', ''], ['wrapper', 'pkg/'], ['nested', 'pkg/sub/']]) {
        const nested = name === 'nested';
        mkdirSync(`${source}/${prefix}`, { recursive: true });
        writeFileSync(`${source}/${prefix}${main}`, header(first));
        writeFileSync(`${source}/${prefix}index.php`, '');
        const file = add(name, 'input.zip', nested ? 'missing' : first, nested ? undefined : main);
        execFileSync('zip', ['-q', file, prefix + main, prefix + 'index.php'], { cwd: source });
    }

    // Rename the second entry after zipping so zip doesn't replace the first (#285).
    for (const [name, a, b] of [['forward', first, second], ['reverse', second, first]]) {
        const file = add(name, 'input.zip', b, main, true, a);
        writeFileSync(`${source}/${main}`, header(a));
        writeFileSync(`${source}/second`, header(b));
        execFileSync('zip', ['-q', file, main, 'second', 'index.php'], { cwd: source });
        execFileSync('zipnote', ['-w', file], { input: `@ second\n@=${main}\n` });
    }
    writeFileSync(add('invalid', 'input.zip', 'invalid', undefined, true), 'broken');
}

writeFileSync(`${work}/blueprint.json`, JSON.stringify({ steps }));
process.env.npm_config_offline = 'true';
playground(runtime, '--wordpress-install-mode=install-from-existing-files-if-needed', `--mount=${cases}:/cases`);

let versions;
for (const { id, kind, folder, filename, expected, path, fallback, known } of tests) {
    const wp = JSON.parse(readFileSync(`${folder}/result.json`));
    versions ??= proposal ? wp.versions : VERSIONS;
    assert.deepEqual(wp, { versions, result: expected, fallback }, id);

    const proc = spawnSync(`${work}/wpry`, ['-parallel', '1', `${folder}/${filename}`]);
    if (proc.error) throw proc.error;
    const got = JSON.parse(proc.stdout);
    let result;
    if (proc.status === 0) result = got[kind];
    else if (proc.status === 1 && got.error.endsWith('no header found')) result = 'missing';
    else if (proc.status === 1 && got.error.startsWith('invalid zip:')) result = 'invalid';
    else throw new Error(`${id}: ${proc.stdout}`);
    assert.deepEqual(result, known ?? wp.result, id);
    assert.equal(got.file, path, id);
    console.log(id, known ? 'known difference #285' : 'ok');
}

if (proposal && (runtime.version !== PLAYGROUND || !isDeepStrictEqual(versions, VERSIONS))) {
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, [
        'Verified upgrade candidate for `conformance/run.mjs`', '',
        `    const PLAYGROUND = '${runtime.version}';`,
        `    const VERSIONS = ${JSON.stringify(versions)};`, '',
    ].join('\n'));
}
