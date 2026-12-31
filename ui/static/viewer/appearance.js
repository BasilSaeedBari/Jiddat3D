/**
 * Semantic role-based coloring with protected-mesh guard (rods, screws, motors,
 * bearings, belts, PCBs, and electronics are never recolored).
 *
 * Adapted from 3D Print Rig by Psych0h3ad (https://github.com/Psych0h3ad/3d-print-rig)
 * Copyright (c) 2026 Psych0h3ad — Licensed under LicenseRef-3D-Print-Rig-1.1
 * See ./LICENSE_3D_PRINT_RIG.txt in this directory.
 */

import * as THREE from 'three';

const ROLES = ['primary', 'accent', 'frame'];
const STORAGE_KEY = 'jiddat3d-hypercube-appearance-v1';
const HEX_RE = /^#[0-9a-f]{6}$/i;

function isValidHex(value) {
	return typeof value === 'string' && HEX_RE.test(value);
}

/**
 * Classifies a HyperCube mesh name into a recolorable role or protected hardware material.
 */
export function classifyHyperCubeNode(name) {
	const n = (name || '').toUpperCase();

	// Explicitly tagged role convention (supports glTF extras and Three.js-sanitized names where ':' is stripped)
	if (n.includes('ROLE:FRAME') || n.includes('ROLEFRAME')) return { role: 'frame', mat: { metalness: 0.72, roughness: 0.34 } };
	if (n.includes('ROLE:ACCENT') || n.includes('ROLEACCENT')) return { role: 'accent', mat: { metalness: 0.04, roughness: 0.56 } };
	if (n.includes('ROLE:BASE') || n.includes('ROLEBASE') || n.includes('ROLE:PRIMARY') || n.includes('ROLEPRIMARY')) return { role: 'primary', mat: { metalness: 0.04, roughness: 0.58 } };
	if (n.includes('ROLE:PROTECTED') || n.includes('ROLEPROTECTED')) return { role: null, preserveOriginal: true, color: '#9ea5ae', mat: { metalness: 0.65, roughness: 0.35 } };

	// Protected hardware & electronics (never recolored by user swatches)
	if (n.startsWith('HW-YROD') || n.startsWith('HW-XROD') || n.startsWith('HW-ZROD')) {
		return { role: null, color: '#cfd4da', mat: { metalness: 0.88, roughness: 0.22 } };
	}
	if (n.includes('Z-NUT') || n.includes('HEATERBLOCK')) {
		return { role: null, color: '#c9a24b', mat: { metalness: 0.82, roughness: 0.32 } };
	}
	if (n.startsWith('HW-LEADSCREW') || n.startsWith('HW-LM') || n.startsWith('HW-GT2-PULLEY') || n.startsWith('HW-COUPLER') || n.includes('F623ZZ') || n.includes('MK8_METAL')) {
		return { role: null, color: '#b8bfc7', mat: { metalness: 0.82, roughness: 0.30 } };
	}
	if (n.startsWith('HW-BELT')) {
		return { role: null, color: '#24262b', mat: { metalness: 0.02, roughness: 0.88 } };
	}
	if (n.includes('PTFE')) {
		return { role: null, color: '#edeae2', mat: { metalness: 0.0, roughness: 0.42 } };
	}
	if (n.includes('NEMA17') || n.includes('REARCAP')) {
		return { role: null, color: '#23262c', mat: { metalness: 0.32, roughness: 0.52 } };
	}
	if (n.includes('EL-BED')) {
		return { role: null, color: '#383d47', mat: { metalness: 0.28, roughness: 0.40 } };
	}
	if (n.includes('EL-PSU')) {
		return { role: null, color: '#bfc6ce', mat: { metalness: 0.78, roughness: 0.34 } };
	}
	if (n.includes('E3DV6_HEATSINK')) {
		return { role: null, color: '#c9ced6', mat: { metalness: 0.88, roughness: 0.28 } };
	}
	if (n.includes('RAMPS-PCB')) {
		return { role: null, color: '#2f6b4f', mat: { metalness: 0.15, roughness: 0.55 } };
	}
	if (n.includes('LCD2004_SCREEN')) {
		return { role: null, color: '#4f86b5', mat: { metalness: 0.10, roughness: 0.25 } };
	}
	if (n.includes('LCD2004_RED')) {
		return { role: null, color: '#9c3636', mat: { metalness: 0.12, roughness: 0.55 } };
	}
	if (n.includes('EL-FAN') || n.includes('HARNESS') || n.includes('ENDSTOP')) {
		return { role: null, color: '#30333a', mat: { metalness: 0.08, roughness: 0.65 } };
	}

	// Extrusion frame rails (Frame role)
	if (n.startsWith('FRM-') && !n.includes('BRK')) {
		return { role: 'frame', mat: { metalness: 0.72, roughness: 0.34 } };
	}

	// Printed accent parts (joiner clamps, extruder/RAMPS mounts, E3D clamp, bed brackets)
	if (
		n.includes('CLAMP') ||
		n.includes('PINK') ||
		n.includes('BRK-BED') ||
		n.includes('LCD_MOUNT') ||
		n.includes('Z-008')
	) {
		return { role: 'accent', mat: { metalness: 0.04, roughness: 0.56 } };
	}

	// Remaining printed structural parts (corners, motor/idler mounts, carriages, Z mounts)
	if (
		n.includes('BRK') ||
		n.startsWith('XY-') ||
		n.startsWith('HE-') ||
		n.startsWith('Z-') ||
		n.includes('MOUNT')
	) {
		return { role: 'primary', mat: { metalness: 0.04, roughness: 0.58 } };
	}

	// Safe default: protect unknown meshes instead of accidentally tinting hardware
	return { role: null, color: '#98a0a8', mat: { metalness: 0.25, roughness: 0.55 } };
}

export function createAppearanceController(rootObject, defaultColors = {}) {
	const defaults = {
		primary: isValidHex(defaultColors.primary) ? defaultColors.primary.toLowerCase() : '#3b2350',
		accent: isValidHex(defaultColors.accent) ? defaultColors.accent.toLowerCase() : '#6b3fa0',
		frame: isValidHex(defaultColors.frame) ? defaultColors.frame.toLowerCase() : '#2a2d34',
	};

	const targets = { primary: [], accent: [], frame: [] };
	const protectedMeshes = [];

	rootObject.traverse((obj) => {
		if (!obj.isMesh) return;
		const extrasRole = obj.userData?.jiddat3d_role || obj.parent?.userData?.jiddat3d_role || '';
		const label = extrasRole || obj.name || obj.parent?.name || '';
		const info = classifyHyperCubeNode(label);

		if (info.role) {
			// Dedicated material per recolorable mesh so swatches never mutate shared GLB materials.
			obj.material = new THREE.MeshStandardMaterial({
				color: new THREE.Color(defaults[info.role]),
				metalness: info.mat.metalness,
				roughness: info.mat.roughness,
				side: THREE.DoubleSide,
			});
			targets[info.role].push(obj);
		} else {
			// Preserve original SolidCraft GLB materials on protected hardware (brass, PCB, LCD, rods, belts).
			// Only assign a fallback gray material if the mesh arrived with no material at all.
			const origMat = obj.material;
			const hasMaterial = origMat && !Array.isArray(origMat) ? Boolean(origMat.isMaterial) : Array.isArray(origMat) && origMat.length > 0;
			if (!hasMaterial) {
				obj.material = new THREE.MeshStandardMaterial({
					color: new THREE.Color(info.color || '#98a0a8'),
					metalness: info.mat.metalness,
					roughness: info.mat.roughness,
					side: THREE.DoubleSide,
				});
			} else if (info.preserveOriginal) {
				const mats = Array.isArray(origMat) ? origMat : [origMat];
				for (const m of mats) {
					if (m && m.isMaterial) m.side = THREE.DoubleSide;
				}
			}
			protectedMeshes.push(obj);
		}

		obj.castShadow = true;
		obj.receiveShadow = true;
		obj.userData.appearanceRole = info.role || 'protected';
	});

	let state = { ...defaults };
	try {
		const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || 'null');
		if (saved?.schema === 'jiddat3d-hypercube-v1') {
			for (const role of ROLES) {
				if (isValidHex(saved.colors?.[role])) {
					state[role] = saved.colors[role].toLowerCase();
				}
			}
		}
	} catch {
		// localStorage may be blocked in private browsing; ignore silently.
	}

	function save() {
		try {
			localStorage.setItem(STORAGE_KEY, JSON.stringify({
				schema: 'jiddat3d-hypercube-v1',
				colors: state,
			}));
		} catch {
			// Ignore storage errors.
		}
	}

	function apply() {
		for (const role of ROLES) {
			for (const mesh of targets[role]) {
				mesh.material.color.set(state[role]);
				if (role === 'frame') {
					const isSilver = state.frame === '#b9bec4';
					mesh.material.metalness = isSilver ? 0.85 : 0.72;
					mesh.material.roughness = isSilver ? 0.28 : 0.34;
				}
			}
		}
	}

	apply();

	return {
		getColors: () => ({ ...state }),
		getCounts: () => ({
			primary: targets.primary.length,
			accent: targets.accent.length,
			frame: targets.frame.length,
			protected: protectedMeshes.length,
		}),
		setColor(role, hex) {
			if (!ROLES.includes(role) || !isValidHex(hex)) return false;
			state[role] = hex.toLowerCase();
			save();
			apply();
			return true;
		},
		reset() {
			state = { ...defaults };
			save();
			apply();
			return { ...state };
		},
	};
}
