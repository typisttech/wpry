import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { WORDPRESS, playground, prepared, work } from './playground.mjs';

mkdirSync(work, { recursive: true });
const site = mkdtempSync(`${work}/wordpress-`);
writeFileSync(`${work}/blueprint.json`, '{"steps":[]}');
playground(site, `--wp=${WORDPRESS}`);
writeFileSync(prepared, JSON.stringify({ site }));
