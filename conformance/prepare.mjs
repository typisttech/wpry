import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { PLAYGROUND, VERSIONS, playground, prepared, proposal, work } from './playground.mjs';

mkdirSync(work, { recursive: true });
execFileSync('go', ['build', '-o', `${work}/wpry`, '../cmd/wpry'], { stdio: 'inherit' });
const site = mkdtempSync(`${work}/wordpress-`);
const version = proposal
    ? execFileSync('npm', ['view', '@wp-playground/cli', 'version'], { encoding: 'utf8' }).trim()
    : PLAYGROUND;
writeFileSync(`${work}/blueprint.json`, '{"steps":[]}');
playground({ site, version }, proposal ? '--wp=latest' : `--wp=${VERSIONS[0]}`);
writeFileSync(prepared, JSON.stringify({ site, version }));
