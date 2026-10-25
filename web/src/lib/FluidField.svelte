<script lang="ts">
	// "Fluid Field" background shader from ThreeUI (threeui.com/fluid-field, "Aura UI fluid
	// background"). The fragment shader is the original apart from its colours and strength (see the note in main()); it is ported from three.js to plain
	// WebGL so no three.js bundle is shipped. The licence of the original is unverified.
	import { onMount } from 'svelte';

	/** 0 = invisible, 1 = fully visible. Changes fade slowly; rendering pauses when invisible. */
	let { level = 1, fadeSeconds = 2.4 }: { level?: number; fadeSeconds?: number } = $props();

	let canvas: HTMLCanvasElement;
	let running = $state(true);
	let draw: (() => void) | null = null;
	let kick: (() => void) | null = null;
	let raf = 0;

	const VERT = `attribute vec2 p; void main(){ gl_Position = vec4(p, 0.0, 1.0); }`;
	const FRAG = `
precision highp float;
uniform float u_time;
uniform vec2 u_resolution;

vec3 mod289(vec3 x) { return x - floor(x * (1.0 / 289.0)) * 289.0; }
vec2 mod289(vec2 x) { return x - floor(x * (1.0 / 289.0)) * 289.0; }
vec3 permute(vec3 x) { return mod289(((x*34.0)+1.0)*x); }

float snoise(vec2 v) {
  const vec4 C = vec4(0.211324865405187, 0.366025403784439, -0.577350269189626, 0.024390243902439);
  vec2 i  = floor(v + dot(v, C.yy));
  vec2 x0 = v -   i + dot(i, C.xx);
  vec2 i1 = (x0.x > x0.y) ? vec2(1.0, 0.0) : vec2(0.0, 1.0);
  vec4 x12 = x0.xyxy + C.xxzz;
  x12.xy -= i1;
  i = mod289(i);
  vec3 p = permute(permute(i.y + vec3(0.0, i1.y, 1.0)) + i.x + vec3(0.0, i1.x, 1.0));
  vec3 m = max(0.5 - vec3(dot(x0,x0), dot(x12.xy,x12.xy), dot(x12.zw,x12.zw)), 0.0);
  m = m*m;
  m = m*m;
  vec3 x = 2.0 * fract(p * C.www) - 1.0;
  vec3 h = abs(x) - 0.5;
  vec3 ox = floor(x + 0.5);
  vec3 a0 = x - ox;
  m *= 1.79284291400159 - 0.85373472095314 * (a0*a0 + h*h);
  vec3 g;
  g.x  = a0.x  * x0.x  + h.x  * x0.y;
  g.yz = a0.yz * x12.xz + h.yz * x12.yw;
  return 130.0 * dot(m, g);
}

void main() {
  vec2 uv = gl_FragCoord.xy / u_resolution.xy;
  uv.x *= u_resolution.x / u_resolution.y;

  vec3 baseColor = vec3(0.012, 0.012, 0.02);
  vec2 st = uv * 0.7;
  st += vec2(snoise(st + u_time * 0.05), snoise(st - u_time * 0.05)) * 0.3;

  float beam = smoothstep(0.1, 0.8, snoise(vec2(st.x + st.y * 1.5 - u_time * 0.15, u_time * 0.02)));
  // Tuned down for KronDNS: our primary hue (220) at low saturation and a neutral
  // slate instead of the original vivid blue and violet, at under half the strength.
  vec3 glow = mix(vec3(0.19, 0.32, 0.57), vec3(0.28, 0.33, 0.40), snoise(uv * 1.5 + u_time * 0.1) * 0.5 + 0.5);

  gl_FragColor = vec4(baseColor + (glow * beam * 0.32), 1.0);
}`;

	function compile(gl: WebGLRenderingContext, type: number, src: string) {
		const s = gl.createShader(type)!;
		gl.shaderSource(s, src);
		gl.compileShader(s);
		if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? 'shader');
		return s;
	}

	onMount(() => {
		const gl = canvas.getContext('webgl', { antialias: false, alpha: false });
		if (!gl) return; // no WebGL: the dark backdrop stays
		const prog = gl.createProgram()!;
		gl.attachShader(prog, compile(gl, gl.VERTEX_SHADER, VERT));
		gl.attachShader(prog, compile(gl, gl.FRAGMENT_SHADER, FRAG));
		gl.linkProgram(prog);
		gl.useProgram(prog);
		const buf = gl.createBuffer();
		gl.bindBuffer(gl.ARRAY_BUFFER, buf);
		gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
		const loc = gl.getAttribLocation(prog, 'p');
		gl.enableVertexAttribArray(loc);
		gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
		const uTime = gl.getUniformLocation(prog, 'u_time');
		const uRes = gl.getUniformLocation(prog, 'u_resolution');

		const resize = () => {
			// Render at most at 1x: this is a soft backdrop and the shader is not cheap.
			const w = Math.max(1, Math.floor(canvas.clientWidth));
			const h = Math.max(1, Math.floor(canvas.clientHeight));
			canvas.width = w;
			canvas.height = h;
			gl.viewport(0, 0, w, h);
			gl.uniform2f(uRes, w, h);
		};
		resize();
		window.addEventListener('resize', resize);

		const start = performance.now();
		draw = () => {
			gl.uniform1f(uTime, (performance.now() - start) / 1000);
			gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
		};
		draw();

		const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches;
		let active = false;
		const loop = () => {
			if (!running) {
				active = false;
				return;
			}
			draw!();
			raf = requestAnimationFrame(loop);
		};
		kick = () => {
			if (!active && !reduced) {
				active = true;
				raf = requestAnimationFrame(loop);
			}
		};
		kick();
		return () => {
			cancelAnimationFrame(raf);
			window.removeEventListener('resize', resize);
			gl.getExtension('WEBGL_lose_context')?.loseContext();
		};
	});

	// Stop drawing once fully faded out; start again as soon as it is asked to fade in.
	let hideTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		clearTimeout(hideTimer);
		if (level > 0) {
			running = true;
			kick?.();
		}
		else hideTimer = setTimeout(() => (running = false), fadeSeconds * 1000 + 100);
		return () => clearTimeout(hideTimer);
	});
</script>

<div class="fluid" aria-hidden="true">
	<canvas bind:this={canvas} style="opacity:{level}; transition: opacity {fadeSeconds}s ease;"></canvas>
</div>

<style>
	.fluid {
		position: fixed;
		inset: 0;
		z-index: 0;
		background: #030306;
		pointer-events: none;
	}
	canvas {
		display: block;
		width: 100%;
		height: 100%;
	}
	@media (prefers-reduced-motion: reduce) {
		canvas {
			transition: none !important;
		}
	}
</style>
