/**
 * Lightweight static GLB / GLB.GZ loader with SHA-256 verification and progress.
 *
 * Adapted from 3D Print Rig by Psych0h3ad (https://github.com/Psych0h3ad/3d-print-rig)
 * Copyright (c) 2026 Psych0h3ad — Licensed under LicenseRef-3D-Print-Rig-1.1
 * See ./LICENSE_3D_PRINT_RIG.txt in this directory.
 */

async function sha256Hex(buffer) {
	const digest = await crypto.subtle.digest('SHA-256', buffer);
	return Array.from(new Uint8Array(digest), (v) => v.toString(16).padStart(2, '0')).join('');
}

async function readResponseBytes(response, expectedTotal, onProgress) {
	const encoding = (response.headers.get('content-encoding') || '').toLowerCase();
	const transparentlyDecoded = Boolean(encoding && encoding !== 'identity');
	const headerLength = Number(response.headers.get('content-length'));
	const total = transparentlyDecoded ? 0 : (headerLength > 0 ? headerLength : expectedTotal || 0);

	if (!response.body || typeof response.body.getReader !== 'function') {
		const bytes = new Uint8Array(await response.arrayBuffer());
		onProgress?.({ loaded: bytes.length, total: bytes.length, percent: 100, phase: 'download' });
		return bytes;
	}

	const reader = response.body.getReader();
	const chunks = [];
	let loaded = 0;

	while (true) {
		const { done, value } = await reader.read();
		if (done) break;
		if (value && value.byteLength) {
			chunks.push(value);
			loaded += value.byteLength;
			const percent = total > 0 && loaded <= total
				? Math.min(99, Math.floor((loaded / total) * 100))
				: null;
			onProgress?.({ loaded, total, percent, phase: 'download' });
		}
	}

	const out = new Uint8Array(loaded);
	let offset = 0;
	for (const chunk of chunks) {
		out.set(chunk, offset);
		offset += chunk.byteLength;
	}
	onProgress?.({ loaded, total: loaded, percent: 100, phase: 'download' });
	return out;
}

export async function loadModel(loader, url, entry = {}, options = {}) {
	const { onProgress, signal } = options;
	const isGzip = entry.encoding === 'gzip' || url.toLowerCase().endsWith('.gz');

	let response = await fetch(url, { signal });
	let usedGzip = isGzip;

	// If a host lacks the .gz sibling, fall back cleanly to uncompressed .glb.
	if (isGzip && response.status === 404 && !entry.sha256) {
		const fallbackUrl = url.replace(/\.gz($|\?)/, '$1');
		response = await fetch(fallbackUrl, { signal });
		usedGzip = false;
	}

	if (!response.ok) {
		throw new Error(`Could not load 3D model (HTTP ${response.status}).`);
	}

	const rawBytes = await readResponseBytes(response, entry.bytes || 0, onProgress);
	signal?.throwIfAborted();

	const hasGzipMagic = rawBytes.length >= 2 && rawBytes[0] === 0x1f && rawBytes[1] === 0x8b;

	if (usedGzip && hasGzipMagic && entry.sha256 && crypto?.subtle) {
		const gzHash = await sha256Hex(rawBytes);
		if (gzHash !== entry.sha256.toLowerCase()) {
			throw new Error('Model integrity check failed (compressed SHA-256 mismatch).');
		}
	}

	onProgress?.({ loaded: rawBytes.length, total: rawBytes.length, percent: 100, phase: 'assembly' });

	// Some CDNs/proxies set Content-Encoding: gzip and transparently decompress in transit.
	let buffer = rawBytes.buffer.slice(rawBytes.byteOffset, rawBytes.byteOffset + rawBytes.byteLength);
	if (usedGzip && hasGzipMagic) {
		if (typeof DecompressionStream === 'undefined') {
			throw new Error('Your browser is too old to decompress this 3D model. Please update your browser.');
		}
		buffer = await new Response(
			new Blob([rawBytes]).stream().pipeThrough(new DecompressionStream('gzip'))
		).arrayBuffer();
	}

	if (entry.decoded_sha256 && crypto?.subtle) {
		const decodedHash = await sha256Hex(buffer);
		if (decodedHash !== entry.decoded_sha256.toLowerCase()) {
			throw new Error('Model integrity check failed (SHA-256 mismatch).');
		}
	}

	signal?.throwIfAborted();
	const basePath = new URL('.', new URL(url, window.location.href)).href;
	return loader.parseAsync(buffer, basePath);
}
