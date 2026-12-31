/**
 * Responsive camera helpers preserving framing across desktop/phone resizes.
 *
 * Adapted from 3D Print Rig by Psych0h3ad (https://github.com/Psych0h3ad/3d-print-rig)
 * Copyright (c) 2026 Psych0h3ad — Licensed under LicenseRef-3D-Print-Rig-1.1
 * See ./LICENSE_3D_PRINT_RIG.txt in this directory.
 */

export function setResponsiveAspect(camera, controls, width, height) {
	const aspect = Math.max(width, 1) / Math.max(height, 1);
	const previous = Number.isFinite(camera.aspect) && camera.aspect > 0 ? camera.aspect : 1;
	const scale = Math.min(1, previous) / Math.min(1, aspect);
	camera.position.sub(controls.target).multiplyScalar(scale).add(controls.target);
	camera.aspect = aspect;
	camera.updateProjectionMatrix();
	controls.update();
}

export function settleCameraPose(camera, controls) {
	const position = camera.position.clone();
	const target = controls.target.clone();
	const up = camera.up.clone();
	const zoom = camera.zoom;
	const damping = controls.enableDamping;
	const autoRotate = controls.autoRotate;
	try {
		controls.enableDamping = false;
		controls.autoRotate = false;
		controls.update();
		controls.target.copy(target);
		camera.up.copy(up);
		camera.zoom = zoom;
		camera.position.copy(position);
		camera.lookAt(target);
		camera.updateProjectionMatrix();
		controls.update();
	} finally {
		controls.enableDamping = damping;
		controls.autoRotate = autoRotate;
	}
}

export function frameResponsiveView(camera, controls) {
	const aspect = Number.isFinite(camera.aspect) && camera.aspect > 0 ? camera.aspect : 1;
	camera.position.sub(controls.target).multiplyScalar(1 / Math.min(1, aspect)).add(controls.target);
	settleCameraPose(camera, controls);
}
