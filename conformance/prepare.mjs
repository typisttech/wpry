import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { PLAYGROUND, VERSIONS, playground, prepared, work } from './playground.mjs';

mkdirSync(work, { recursive: true });
const site = mkdtempSync(`${work}/wordpress-`);
const runtime = { site, version: PLAYGROUND };
writeFileSync(`${work}/blueprint.json`, '{"steps":[]}');
playground(runtime, `--wp=${VERSIONS[0]}`);
writeFileSync(prepared, JSON.stringify(runtime));
