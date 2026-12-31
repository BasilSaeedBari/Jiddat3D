/**
 * HyperCube 200x200x200 lightweight Three.js r180 viewer.
 *
 * Adapted from 3D Print Rig by Psych0h3ad (https://github.com/Psych0h3ad/3d-print-rig)
 * Copyright (c) 2026 Psych0h3ad — Licensed under LicenseRef-3D-Print-Rig-1.1
 * Three.js r180 — Copyright (c) 2010-2025 three.js authors (MIT)
 *
 * Coordinate conventions supported via manifest.coord_space:
 *   - "m-y-up" (SolidCraft native GLB): metres, Y-up, +Z front (-Z rear) -> identity
 *   - "mm-z-up" (legacy CAD exports): [x, y, z] -> [x / 1000, z / 1000, -y / 1000]
 */

import * as THREE from 'three';
import { OrbitControls } from './vendor/OrbitControls.js';
import { GLTFLoader } from './vendor/GLTFLoader.js';
import { RoomEnvironment } from './vendor/RoomEnvironment.js';
import { loadModel } from './model-loader.js';
import { setResponsiveAspect, settleCameraPose, frameResponsiveView } from './responsive-camera.mjs';
import { createAppearanceController } from './appearance.js?v=20';

const MANIFEST_URL = '/static/models/hypercube/manifest.json?v=20';
const BG_COLOR = 0xfbf7f0; // Jiddat3D Ivory

const mount = document.getElementById('hc-viewer-root');
if (mount) {
	setupClickToLoad(mount);
}

function setupClickToLoad(root) {
	const trigger = root.querySelector('[data-viewer-load]');
	const cover = root.querySelector('[data-viewer-cover]');
	const shell = root.querySelector('[data-viewer-shell]');
	if (!trigger || !cover || !shell) return;

	let initialized = false;
	trigger.addEventListener('click', () => {
		if (initialized) return;
		initialized = true;
		cover.classList.add('hidden');
		shell.classList.remove('hidden');
		initViewer(root, shell);
	});
}

async function initViewer(root, shell) {
	const stage = shell.querySelector('[data-viewer-stage]');
	const statusEl = shell.querySelector('[data-viewer-status]');
	const statusBar = shell.querySelector('[data-viewer-progress-bar]');
	const overlay = shell.querySelector('[data-viewer-overlay]');
	const errorBox = shell.querySelector('[data-viewer-error]');
	const errorText = shell.querySelector('[data-viewer-error-text]');
	const modelNote = shell.querySelector('[data-viewer-model-note]');
	const swatchesRoot = shell.querySelector('[data-viewer-swatches]');
	const fsBtn = shell.querySelector('[data-viewer-fullscreen]');

	const setStatus = (msg, percent = null) => {
		if (statusEl) statusEl.textContent = msg;
		if (statusBar) {
			if (percent === null) {
				statusBar.style.width = '35%';
			} else {
				statusBar.style.width = `${Math.max(5, Math.min(100, percent))}%`;
			}
		}
	};

	const showFallback = (message) => {
		if (overlay) overlay.classList.add('hidden');
		if (errorBox) errorBox.classList.remove('hidden');
		if (errorText) errorText.textContent = message;
	};

	let renderer;
	let scene;
	let camera;
	let controls;
	let pmrem;
	let envRT;
	let animId = null;
	let resizeObserver = null;
	const abort = new AbortController();

	try {
		setStatus('Checking model manifest…', 10);
		const manifestResp = await fetch(MANIFEST_URL, { cache: 'no-cache', signal: abort.signal });
		if (!manifestResp.ok) {
			throw new Error('Model manifest could not be found yet. Drop your exported .glb into ui/static/models/hypercube/ and update manifest.json.');
		}
		const manifest = await manifestResp.json();
		const entry = Array.isArray(manifest.models) ? manifest.models[0] : null;
		if (!entry || !entry.file) {
			showFallback('No assembled HyperCube .glb model is registered in manifest.json yet. Export the assembly to ui/static/models/hypercube/ and refresh.');
			return;
		}

		if (modelNote && manifest.variant_label) {
			modelNote.textContent = manifest.variant_label;
		}

		// Initialize WebGL only after manifest confirms a model exists.
		const width = Math.max(stage.clientWidth, 300);
		const height = Math.max(stage.clientHeight, 260);

		renderer = new THREE.WebGLRenderer({ antialias: true, alpha: false, powerPreference: 'default' });
		renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
		renderer.setSize(width, height, false);
		renderer.outputColorSpace = THREE.SRGBColorSpace;
		renderer.toneMapping = THREE.ACESFilmicToneMapping;
		renderer.toneMappingExposure = 1.04;
		renderer.shadowMap.enabled = true;
		renderer.shadowMap.type = THREE.PCFSoftShadowMap;
		renderer.domElement.className = 'block w-full h-full touch-none';
		renderer.domElement.setAttribute('aria-label', 'Interactive 3D view of the HyperCube 200x200x200 printer');
		stage.appendChild(renderer.domElement);

		scene = new THREE.Scene();
		scene.background = new THREE.Color(BG_COLOR);

		// Soft studio lighting matching the warm Ivory light theme
		pmrem = new THREE.PMREMGenerator(renderer);
		envRT = pmrem.fromScene(new RoomEnvironment(), 0.04);
		scene.environment = envRT.texture;
		scene.environmentIntensity = 0.72;

		const hemiLight = new THREE.HemisphereLight(0xfffaf2, 0xd8cec0, 0.85);
		scene.add(hemiLight);

		const keyLight = new THREE.DirectionalLight(0xfff8ee, 1.35);
		keyLight.position.set(1.2, 1.8, 1.1);
		keyLight.castShadow = true;
		keyLight.shadow.mapSize.set(1024, 1024);
		keyLight.shadow.camera.near = 0.2;
		keyLight.shadow.camera.far = 6;
		const shadowExtent = 0.55;
		keyLight.shadow.camera.left = -shadowExtent;
		keyLight.shadow.camera.right = shadowExtent;
		keyLight.shadow.camera.top = shadowExtent;
		keyLight.shadow.camera.bottom = -shadowExtent;
		keyLight.shadow.bias = -0.0004;
		scene.add(keyLight);

		const rimLight = new THREE.DirectionalLight(0xdfd5f5, 0.55);
		rimLight.position.set(-1.1, 0.9, -1.0);
		scene.add(rimLight);

		// Subtle floor grid & shadow receiver
		const grid = new THREE.GridHelper(1.2, 24, 0xcbbdc9, 0xe8dfd5);
		grid.position.y = 0.0002;
		grid.material.opacity = 0.55;
		grid.material.transparent = true;
		scene.add(grid);

		const floor = new THREE.Mesh(
			new THREE.PlaneGeometry(3, 3),
			new THREE.ShadowMaterial({ opacity: 0.14 })
		);
		floor.rotation.x = -Math.PI / 2;
		floor.receiveShadow = true;
		scene.add(floor);

		camera = new THREE.PerspectiveCamera(34, width / height, 0.01, 20);
		controls = new OrbitControls(camera, renderer.domElement);
		controls.enableDamping = true;
		controls.dampingFactor = 0.08;
		controls.minDistance = 0.18;
		controls.maxDistance = 2.6;
		controls.maxPolarAngle = Math.PI * 0.495;

		// Load & verify GLB/GLB.GZ via adapted 3d-print-rig loader
		setStatus('Downloading 3D model…', 20);
		const modelUrlObj = new URL(entry.file, new URL(MANIFEST_URL, window.location.href));
		if (entry.sha256) modelUrlObj.searchParams.set('v', entry.sha256.slice(0, 8));
		const modelUrl = modelUrlObj.href;
		const loader = new GLTFLoader();
		const gltf = await loadModel(loader, modelUrl, entry, {
			signal: abort.signal,
			onProgress(evt) {
				if (evt.phase === 'assembly') {
					setStatus('Assembling 3D geometry…', 95);
				} else if (evt.percent !== null) {
					setStatus(`Downloading 3D model… ${evt.percent}%`, Math.max(15, Math.min(92, evt.percent)));
				}
			},
		});

		// Handle coordinate space via manifest.coord_space:
		// - "m-y-up" (SolidCraft native GLB): already metres, Y-up, +Z front (-Z rear)
		// - "mm-z-up" (legacy CAD exports): [x, y, z] -> [x/1000, z/1000, -y/1000]
		const cadGroup = new THREE.Group();
		cadGroup.name = 'HyperCube_CAD_Root';
		const coordSpace = (manifest.coord_space || 'mm-z-up').toLowerCase();
		if (coordSpace === 'mm-z-up') {
			cadGroup.rotation.x = -Math.PI / 2;
			cadGroup.scale.setScalar(0.001);
		}
		cadGroup.add(gltf.scene);

		// Compute smooth/flat normals if the exported GLB omitted them
		gltf.scene.traverse((obj) => {
			if (obj.isMesh && obj.geometry && !obj.geometry.attributes.normal) {
				obj.geometry.computeVertexNormals();
			}
		});

		// Center X/Z around origin and rest bottom on Y = 0
		cadGroup.updateMatrixWorld(true);
		const rawBox = new THREE.Box3().setFromObject(cadGroup);
		const rawCenter = rawBox.getCenter(new THREE.Vector3());
		cadGroup.position.set(-rawCenter.x, -rawBox.min.y, -rawCenter.z);
		scene.add(cadGroup);

		cadGroup.updateMatrixWorld(true);
		const bounds = new THREE.Box3().setFromObject(cadGroup);
		const size = bounds.getSize(new THREE.Vector3());
		const center = bounds.getCenter(new THREE.Vector3());
		const maxDim = Math.max(size.x, size.y, size.z, 0.25);

		// Appearance picker (Primary, Accent, Frame) with protected-mesh guard
		const appearance = createAppearanceController(gltf.scene, manifest.default_colors || {});
		wireSwatches(swatchesRoot, manifest.swatches || {}, appearance);

		// Camera presets
		const presets = {
			iso: () => {
				controls.target.copy(center);
				camera.position.set(center.x + maxDim * 1.48, center.y + maxDim * 0.96, center.z + maxDim * 1.68);
				frameResponsiveView(camera, controls);
			},
			front: () => {
				controls.target.copy(center);
				camera.position.set(center.x, center.y + size.y * 0.08, center.z + maxDim * 2.1);
				frameResponsiveView(camera, controls);
			},
			top: () => {
				controls.target.copy(center);
				camera.position.set(center.x, center.y + maxDim * 2.15, center.z + 0.02);
				frameResponsiveView(camera, controls);
			},
			reset: () => {
				presets.iso();
			},
		};

		presets.iso();

		shell.querySelectorAll('[data-camera-preset]').forEach((btn) => {
			btn.addEventListener('click', () => {
				const key = btn.getAttribute('data-camera-preset');
				if (presets[key]) presets[key]();
				shell.querySelectorAll('[data-camera-preset]').forEach((other) => {
					const active = other === btn && key !== 'reset';
					other.setAttribute('aria-pressed', active ? 'true' : 'false');
					other.classList.toggle('bg-plum', active);
					other.classList.toggle('text-white', active);
					other.classList.toggle('bg-white', !active);
					other.classList.toggle('text-plum', !active);
				});
			});
		});

		// Optional fullscreen toggle
		if (fsBtn && document.fullscreenEnabled) {
			fsBtn.classList.remove('hidden');
			fsBtn.addEventListener('click', () => {
				if (document.fullscreenElement === shell) {
					document.exitFullscreen().catch(() => {});
				} else {
					shell.requestFullscreen?.().catch(() => {});
				}
			});
			document.addEventListener('fullscreenchange', () => {
				const active = document.fullscreenElement === shell;
				fsBtn.textContent = active ? 'Exit fullscreen' : 'Fullscreen';
				fsBtn.setAttribute('aria-pressed', active ? 'true' : 'false');
				shell.classList.toggle('rounded-none', active);
				shell.classList.toggle('border-0', active);
				shell.classList.toggle('flex', active);
				shell.classList.toggle('flex-col', active);
				shell.classList.toggle('h-screen', active);
				stage.classList.toggle('flex-1', active);
				stage.classList.toggle('aspect-[4/3]', !active);
				handleResize();
			});
		}

		// Responsive resize using 3d-print-rig's aspect helper
		const handleResize = () => {
			if (!stage.isConnected) return;
			const w = Math.max(stage.clientWidth, 1);
			const h = Math.max(stage.clientHeight, 1);
			renderer.setSize(w, h, false);
			setResponsiveAspect(camera, controls, w, h);
			settleCameraPose(camera, controls);
		};
		if (typeof ResizeObserver !== 'undefined') {
			resizeObserver = new ResizeObserver(handleResize);
			resizeObserver.observe(stage);
		}
		window.addEventListener('resize', handleResize);

		// Render loop (pause when tab is hidden)
		const render = () => {
			if (!stage.isConnected) {
				cancelAnimationFrame(animId);
				return;
			}
			animId = requestAnimationFrame(render);
			if (document.hidden) return;
			controls.update();
			renderer.render(scene, camera);
		};
		render();

		// Reveal viewer
		if (overlay) overlay.classList.add('hidden');
		root.setAttribute('data-viewer-ready', 'true');
	} catch (err) {
		console.error('[HyperCube Viewer]', err);
		showFallback(err?.message || 'Unable to initialize the 3D viewer on this device.');
		renderer?.dispose();
		envRT?.dispose();
		pmrem?.dispose();
		resizeObserver?.disconnect();
	}
}

function wireSwatches(container, swatchDefs, appearance) {
	if (!container) return;
	const counts = appearance.getCounts();
	const roleMeta = [
		{ key: 'primary', label: 'Primary' },
		{ key: 'accent', label: 'Accent' },
		{ key: 'frame', label: 'Frame' },
	].filter((r) => counts[r.key] > 0);

	if (!roleMeta.length) return;
	container.classList.remove('hidden');

	const buttonsByRole = new Map();

	const syncActive = () => {
		const colors = appearance.getColors();
		for (const [role, btns] of buttonsByRole.entries()) {
			for (const b of btns) {
				const selected = b.dataset.hex.toLowerCase() === colors[role].toLowerCase();
				b.setAttribute('aria-pressed', selected ? 'true' : 'false');
				b.classList.toggle('ring-2', selected);
				b.classList.toggle('ring-purple', selected);
				b.classList.toggle('ring-offset-2', selected);
			}
		}
	};

	const row = container.querySelector('[data-swatch-groups]');
	if (!row) return;
	row.innerHTML = '';

	for (const role of roleMeta) {
		const group = document.createElement('div');
		group.className = 'flex items-center gap-1.5';

		const label = document.createElement('span');
		label.className = 'text-xs font-bold text-ink-muted mr-0.5';
		label.textContent = role.label;
		group.appendChild(label);

		const options = swatchDefs[role.key] || [];
		const btns = [];
		for (const opt of options) {
			const btn = document.createElement('button');
			btn.type = 'button';
			btn.dataset.hex = opt.hex;
			btn.title = `${role.label}: ${opt.label}`;
			btn.setAttribute('aria-label', `${role.label} color ${opt.label}`);
			btn.className = 'w-5 h-5 rounded-full border border-line-strong transition-transform hover:scale-110 focus-visible:outline focus-visible:outline-2 focus-visible:outline-purple';
			btn.style.backgroundColor = opt.hex;
			btn.addEventListener('click', () => {
				appearance.setColor(role.key, opt.hex);
				syncActive();
			});
			btns.push(btn);
			group.appendChild(btn);
		}
		buttonsByRole.set(role.key, btns);
		row.appendChild(group);
	}

	const resetBtn = container.querySelector('[data-swatch-reset]');
	if (resetBtn) {
		resetBtn.addEventListener('click', () => {
			appearance.reset();
			syncActive();
		});
	}

	syncActive();
}
