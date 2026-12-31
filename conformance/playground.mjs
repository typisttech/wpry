import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';

export const PLAYGROUND = '3.1.73';
export const VERSIONS = ['7.2', '8.5.14', '1.9.2']; // WordPress, PHP, libzip
export const proposal = process.env.GITHUB_EVENT_NAME === 'schedule';
export const work = resolve('_artifacts');
export const prepared = `${work}/prepared.json`;

export function playground({ site, version }, ...args) {
    execFileSync('npx', [
        '-y', `@wp-playground/cli@${version}`, 'run-blueprint', '--php=8.5',
        `--mount-before-install=${site}:/wordpress`, '--blueprint=blueprint.json', ...args,
    ], { cwd: work, stdio: 'inherit' });
}
