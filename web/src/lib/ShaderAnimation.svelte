<script lang="ts">
	// Shader Animation by Ali Imam (designali-in), from 21st.dev. The fragment
	// shader is unchanged; it is ported from three.js to plain WebGL so no
	// three.js bundle (~600 KB) is shipped. Check the original's license before release.
	import { onMount } from 'svelte';

	// The rings start in the middle and travel outwards at 0.75 screen-heights per second,
	// so after `duration` milliseconds they have left the screen. The animation then
	// stops on that last (nearly dark) frame instead of looping.
	let { duration = 3400, onend }: { duration?: number; onend?: () => void } = $props();

	let canvas: HTMLCanvasElement;

	const VERT = `attribute vec2 p; void main(){ gl_Position = vec4(p, 0.0, 1.0); }`;
	const FRAG = `
precision highp float;
uniform vec2 resolution;
uniform float time;
void main(void) {
  vec2 uv = (gl_FragCoord.xy * 2.0 - resolution.xy) / min(resolution.x, resolution.y);
  float t = time*0.05;
  float lineWidth = 0.002;
  vec3 color = vec3(0.0);
  for(int j = 0; j < 3; j++){
    for(int i=0; i < 5; i++){
      color[j] += lineWidth*float(i*i) / abs(fract(t - 0.01*float(j)+float(i)*0.01)*5.0 - length(uv) + mod(uv.x+uv.y, 0.2));
    }
  }
  gl_FragColor = vec4(color[0],color[1],color[2],1.0);
}`;

	function compile(gl: WebGLRenderingContext, type: number, src: string) {
		const s = gl.createShader(type)!;
		gl.shaderSource(s, src);
		gl.compileShader(s);
		if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? 'shader');
		return s;
	}

	onMount(() => {
		const gl = canvas.getContext('webgl', { antialias: true });
		if (!gl) return; // no WebGL: the black backdrop remains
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

		const uRes = gl.getUniformLocation(prog, 'resolution');
		const uTime = gl.getUniformLocation(prog, 'time');

		const resize = () => {
			const dpr = window.devicePixelRatio || 1;
			canvas.width = canvas.clientWidth * dpr;
			canvas.height = canvas.clientHeight * dpr;
			gl.viewport(0, 0, canvas.width, canvas.height);
			gl.uniform2f(uRes, canvas.width, canvas.height);
		};
		resize();

		// The original adds 0.05 per frame (60 fps) = 3 units per second.
		const start = performance.now();
		let raf = 0;
		let done = false;
		const draw = (ms: number) => {
			gl.uniform1f(uTime, 0.2 + (ms / 1000) * 3);
			gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
		};
		const frame = () => {
			const ms = Math.min(duration, performance.now() - start);
			draw(ms);
			if (ms < duration) raf = requestAnimationFrame(frame);
			else {
				done = true;
				onend?.();
			}
		};
		frame();
		// A resize clears the canvas; redraw the frame we stopped on.
		const redraw = () => {
			resize();
			if (done) draw(duration);
		};
		window.addEventListener('resize', redraw);

		return () => {
			cancelAnimationFrame(raf);
			window.removeEventListener('resize', redraw);
			gl.getExtension('WEBGL_lose_context')?.loseContext();
		};
	});
</script>

<canvas bind:this={canvas}></canvas>

<style>
	canvas {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		display: block;
		background: #000;
	}
</style>
