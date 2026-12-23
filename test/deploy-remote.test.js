// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

// Runs scripts/deploy-remote.sh with stub commands. The stub service answers
// when the installed binary contains "good" and changes its PID ("crash loop")
// when it contains "crash".
const script = fs.readFileSync(path.resolve('scripts/deploy-remote.sh'), 'utf8');
let dir;
const file = (name) => path.join(dir, name);
const read = (name) => fs.readFileSync(file(name), 'utf8');

beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'horst-deploy-'));
    fs.mkdirSync(file('stubs'));
    const stub = (name, body) => fs.writeFileSync(file(`stubs/${name}`), `#!/bin/bash\n${body}\n`, { mode: 0o755 });
    stub('sudo', 'exec "$@"');
    stub('install', 'cp "${@: -2:1}" "${@: -1}"');
    stub('journalctl', 'true');
    stub('curl', 'grep -q good "$HORST_BIN"');
    // The script targets GNU sed. The macOS sed needs an explicit empty suffix after -i.
    if (process.platform === 'darwin') {
        stub('sed', `
args=()
for arg in "$@"; do
    args+=("$arg")
    if [ "$arg" = -i ]; then args+=(''); fi
done
exec /usr/bin/sed "\${args[@]}"`);
    }
    stub('systemctl', `
echo "$*" >> "${file('calls')}"
if [ "$1" = show ]; then
    if grep -q crash "$HORST_BIN"; then echo $RANDOM$RANDOM; else echo 42; fi
fi
[ "$1" != list-unit-files ]`);
    fs.writeFileSync(file('bin'), 'good old');
    fs.writeFileSync(file('env'), 'ARGS="-port 443 -push-enable -pprof"\n');
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

function deploy(content) {
    if (content != null) fs.writeFileSync(file('upload'), content);
    return spawnSync('bash', ['-s', '--', file('upload'), 'https://example.test/api/stats'], {
        input: script,
        encoding: 'utf8',
        env: {
            ...process.env,
            PATH: `${file('stubs')}:${process.env.PATH}`,
            HORST_BIN: file('bin'),
            HORST_ENVFILE: file('env'),
            HORST_HEALTH_TIMEOUT: '1',
            HORST_SETTLE: '0',
        },
    });
}

describe('deploy-remote.sh', () => {
    it('installs a healthy version and keeps the previous one', () => {
        const r = deploy('good new');
        expect(r.status, r.stdout + r.stderr).toBe(0);
        expect(read('bin')).toBe('good new');
        expect(read('bin.prev')).toBe('good old');
        expect(read('env')).toBe('ARGS="-port 443 -pprof"\n');
        expect(read('calls')).not.toMatch(/^stop/m);
    });

    it.each(['silent new', 'crash good new'])('rolls back the binary and the env file: %s', (content) => {
        const r = deploy(content);
        expect(r.status).toBe(1);
        expect(r.stdout).toContain('The previous version runs again');
        expect(read('bin')).toBe('good old');
        expect(read('env')).toContain('-push-enable');
    });

    it('changes nothing when the upload is missing', () => {
        const r = deploy(null);
        expect(r.status).toBe(1);
        expect(read('bin')).toBe('good old');
        expect(fs.existsSync(file('calls'))).toBe(false);
    });
});
