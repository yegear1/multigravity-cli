import { execFileSync } from 'node:child_process';
import { chmodSync, copyFileSync, existsSync, mkdirSync, readdirSync, statSync } from 'node:fs';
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
	const isLinux = triple.includes('linux');

	const goos = isWindows ? 'windows' : isLinux ? 'linux' : null;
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

function latestMtimeMs(targetPath) {
	if (!existsSync(targetPath)) return 0;
	const st = statSync(targetPath);
	if (!st.isDirectory()) return st.mtimeMs;
	let latest = 0;
	for (const entry of readdirSync(targetPath, { withFileTypes: true })) {
		if (entry.name.endsWith('_test.go')) continue;
		const full = join(targetPath, entry.name);
		const mtime = entry.isDirectory() ? latestMtimeMs(full) : statSync(full).mtimeMs;
		if (mtime > latest) latest = mtime;
	}
	return latest;
}

function isSidecarFresh(outPath) {
	if (!existsSync(outPath)) return false;
	const binMtime = statSync(outPath).mtimeMs;
	const inputs = [
		join(repoRoot, 'go.mod'),
		join(repoRoot, 'go.sum'),
		join(repoRoot, 'cmd'),
		join(repoRoot, 'internal')
	];
	for (const input of inputs) {
		if (latestMtimeMs(input) > binMtime) return false;
	}
	return true;
}

const args = new Set(process.argv.slice(2));
const ifStale = args.has('--if-stale');
const skipEnv = process.env.SKIP_SIDECAR_BUILD === '1';

const triple = detectTargetTriple();
const { goos, goarch, ext } = mapGoTarget(triple);
mkdirSync(binariesDir, { recursive: true });
const outFile = join(binariesDir, `multigravity-${triple}${ext}`);

if ((skipEnv && existsSync(outFile)) || (ifStale && isSidecarFresh(outFile))) {
	console.log(`Sidecar is up to date (skipping Go build) -> ${outFile}`);
	process.exit(0);
}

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
