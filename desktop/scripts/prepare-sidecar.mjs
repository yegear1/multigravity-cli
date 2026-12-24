import { execFileSync } from 'node:child_process';
import { chmodSync, copyFileSync, existsSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = dirname(fileURLToPath(import.meta.url));
const desktopDir = resolve(scriptDir, '..');
const repoRoot = resolve(desktopDir, '..');
const binariesDir = join(desktopDir, 'src-tauri', 'binaries');

function detectTargetTriple() {
	if (process.env.TAURI_ENV_TARGET_TRIPLE) {
		return process.env.TAURI_ENV_TARGET_TRIPLE.trim();
	}
	const out = execFileSync('rustc', ['-vV'], { encoding: 'utf8' });
	const match = out.match(/^host:\s*(\S+)/m);
	if (!match) {
		throw new Error('Unable to detect Rust host target triple from `rustc -vV`.');
	}
	return match[1];
}

function mapGoTarget(triple) {
	const isWindows = triple.includes('windows');
	const isDarwin = triple.includes('apple-darwin');
	const isLinux = triple.includes('linux');

	const goos = isWindows ? 'windows' : isDarwin ? 'darwin' : isLinux ? 'linux' : null;
	const goarch = triple.startsWith('x86_64-')
		? 'amd64'
		: triple.startsWith('aarch64-')
			? 'arm64'
			: triple.startsWith('i686-')
				? '386'
				: null;

	if (!goos || !goarch) {
		throw new Error(`Unsupported target triple for Go sidecar build: ${triple}`);
	}
	return { goos, goarch, ext: isWindows ? '.exe' : '' };
}

function findGoBinary() {
	const ext = process.platform === 'win32' ? '.exe' : '';
	const sdkGo = join(repoRoot, 'bin', '_go-sdk', 'go', 'bin', `go${ext}`);
	if (existsSync(sdkGo)) return sdkGo;
	try {
		execFileSync(`go${ext}`, ['version'], { stdio: 'ignore' });
		return `go${ext}`;
	} catch {
		return null;
	}
}

const triple = detectTargetTriple();
const { goos, goarch, ext } = mapGoTarget(triple);
mkdirSync(binariesDir, { recursive: true });
const outFile = join(binariesDir, `multigravity-${triple}${ext}`);

const goBin = findGoBinary();
if (goBin) {
	console.log(`Building multigravity sidecar (${goos}/${goarch}) -> ${outFile}`);
	execFileSync(goBin, ['build', '-ldflags=-s -w', '-o', outFile, './cmd/multigravity'], {
		cwd: repoRoot,
		stdio: 'inherit',
		env: {
			...process.env,
			GOOS: goos,
			GOARCH: goarch,
			CGO_ENABLED: '0'
		}
	});
} else {
	const prebuilt = join(repoRoot, 'bin', `multigravity${ext}`);
	const hostMatches =
		(process.platform === 'win32' && goos === 'windows') ||
		(process.platform === 'darwin' && goos === 'darwin') ||
		(process.platform === 'linux' && goos === 'linux');
	if (hostMatches && existsSync(prebuilt)) {
		console.log(`Go not found; copying prebuilt sidecar ${prebuilt} -> ${outFile}`);
		copyFileSync(prebuilt, outFile);
	} else {
		throw new Error(
			`Go toolchain not found and no matching prebuilt binary at ${prebuilt}. Install Go 1.27+ to build the sidecar.`
		);
	}
}

if (goos !== 'windows') {
	chmodSync(outFile, 0o755);
}
