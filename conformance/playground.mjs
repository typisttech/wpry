import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';

export const WORDPRESS = '7.2';
export const PHP = '8.5';
export const work = resolve('_artifacts');
export const prepared = `${work}/prepared.json`;

export function playground(site, ...args) {
    execFileSync(resolve('node_modules/.bin/wp-playground-cli'), [
        'run-blueprint', `--php=${PHP}`,
        `--mount-before-install=${site}:/wordpress`, '--blueprint=blueprint.json', ...args,
    ], { cwd: work, stdio: 'inherit' });
}
