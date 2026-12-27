// Compatibility front end. Registration and all writes are handled by dz new.
import {spawnSync} from 'node:child_process';
import {dirname, join, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const [id, name, dest, key='', ...extra] = process.argv.slice(2);
if (!id || !name || !dest || extra.length) {
  console.error('node new.mjs <id> <display-name> <new-directory> [public-key]');
  process.exitCode = 3;
} else {
  const kit = dirname(fileURLToPath(import.meta.url));
  const args = ['new', id, '--name', name, '--dest', resolve(dest), '--kit', kit, '--public-key', key];
  const cmd = process.env.DZ_BIN;
  const result = spawnSync(cmd || 'go', cmd ? args : ['-C', join(kit, 'sdk'), 'run', './cmd/dz', ...args], {
    stdio: 'inherit', windowsHide: true
  });
  if (result.error) console.error(result.error.message);
  process.exitCode = result.status ?? 3;
}
