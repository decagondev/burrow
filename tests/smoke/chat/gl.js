// gl.js - the page of make browser-gl-smoke (W61-S10): what Firefox draws
// with OpenGL on Burrow, and how fast. ?card and ?cpu only name the run,
// so that tests/smoke/alpine-gl-host.sh can put the two beside each other.
// A picture is checked by reading it back; then a heavy one is drawn as
// often as it goes, then with the screen; a long page is scrolled and a
// clip made here is played three times its size. The last picture stays
// for the smoke's screendump; with &close the page closes its window instead,
// which ends a Firefox that has none.
'use strict';
const [run, then] = location.search.slice(1).split('&');
const SECONDS = 3;
const gl = $('gl').getContext('webgl2', { antialias: false, preserveDrawingBuffer: true, failIfMajorPerformanceCaveat: false });

const VERTEX = `#version 300 es
  in vec2 at; out vec2 where;
  void main() { where = at; gl_Position = vec4(at, 0.0, 1.0); }`;
const PLAIN = `#version 300 es
  precision highp float; out vec4 colour;
  void main() { colour = vec4(0.125, 0.75, 0.25, 1.0); }`;
// Mandelbrot's set: work for each pixel, as a game's lights are
const HEAVY = `#version 300 es
  precision highp float; in vec2 where; uniform float turn; out vec4 colour;
  void main() {
    vec2 c = vec2(where.x * 1.4 - 0.6, where.y * 1.1) * (1.0 + 0.1 * sin(turn)), z = c; float n = 0.0;
    for (int i = 0; i < 200; i++) { z = vec2(z.x * z.x - z.y * z.y, 2.0 * z.x * z.y) + c; if (dot(z, z) > 4.0) break; n += 1.0; }
    colour = vec4(n / 200.0, fract(n / 20.0), 0.3, 1.0);
  }`;

function program(fragment) {
  const p = gl.createProgram();
  for (const [kind, text] of [[gl.VERTEX_SHADER, VERTEX], [gl.FRAGMENT_SHADER, fragment]]) {
    const s = gl.createShader(kind);
    gl.shaderSource(s, text);
    gl.compileShader(s);
    must(gl.getShaderParameter(s, gl.COMPILE_STATUS), gl.getShaderInfoLog(s));
    gl.attachShader(p, s);
  }
  gl.bindAttribLocation(p, 0, 'at');
  gl.linkProgram(p);
  must(gl.getProgramParameter(p, gl.LINK_STATUS), gl.getProgramInfoLog(p));
  return p;
}

function shape(points) {
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(points), gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0);
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
}

const pixel = (x, y) => { const p = new Uint8Array(4); gl.readPixels(x, y, 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, p); return p.join(); };

function picture() {
  must(gl, 'no WebGL 2');
  gl.useProgram(program(PLAIN));
  shape([-0.8, -0.8, 0.8, -0.8, 0, 0.8]);
  gl.clearColor(0.25, 0, 0.5, 1);
  gl.clear(gl.COLOR_BUFFER_BIT);
  gl.drawArrays(gl.TRIANGLES, 0, 3);
  must(pixel(450, 200) === '32,191,64,255', 'inside it is ' + pixel(450, 200));
  must(pixel(20, 430) === '64,0,128,255', 'outside it is ' + pixel(20, 430));
  must(gl.getError() === 0, 'an error of OpenGL');
  return gl.getParameter(gl.getExtension('WEBGL_debug_renderer_info').UNMASKED_RENDERER_WEBGL);
}

// heavy is a function that draws picture n.
function heavy() {
  const p = program(HEAVY), turn = gl.getUniformLocation(p, 'turn');
  return (n) => { gl.useProgram(p); gl.uniform1f(turn, n / 30); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4); };
}

async function rate() {
  const draw = heavy();
  shape([-1, -1, 1, -1, -1, 1, 1, 1]);
  draw(0);
  pixel(0, 0); // the shader is made by now
  const from = performance.now();
  let n = 0;
  for (; performance.now() - from < SECONDS * 1000; n++) {
    draw(n);
    pixel(0, 0); // it waits for the picture
    if (n % 20 === 0) await sleep(0);
  }
  return (n * 1000 / (performance.now() - from)).toFixed(1) + ' a second';
}

// frames counts the screen's pictures while each does its part.
function frames(each) {
  return new Promise((yes) => {
    const from = performance.now();
    let n = 0;
    const next = (now) => {
      if (now - from > SECONDS * 1000) { yes((n * 1000 / (now - from)).toFixed(1) + ' a second'); return; }
      each(n++);
      requestAnimationFrame(next);
    };
    requestAnimationFrame(next);
  });
}

async function scrolled() {
  const long = $('long');
  for (let i = 0; i < 200; i++) long.append(Object.assign(document.createElement('p'), { textContent: 'line ' + i }));
  long.style.display = 'block';
  const r = await frames((n) => scrollTo(0, n * 40 % 20000));
  long.style.display = 'none';
  scrollTo(0, 0);
  return r;
}

async function video() {
  const c = Object.assign(document.createElement('canvas'), { width: 320, height: 160 }), g = c.getContext('2d');
  const paint = setInterval(() => { g.fillStyle = '#20c040'; g.fillRect(0, 0, 320, 160); g.fillStyle = '#000'; g.fillRect(Date.now() / 10 % 320, 0, 9, 160); }, 33);
  const rec = new MediaRecorder(c.captureStream(30), { mimeType: 'video/webm; codecs="vp8"' }), parts = [];
  rec.ondataavailable = (e) => parts.push(e.data);
  const done = new Promise((yes) => { rec.onstop = yes; });
  rec.start();
  await sleep(2000);
  rec.stop();
  await done;
  clearInterval(paint);
  const v = $('video');
  v.src = URL.createObjectURL(new Blob(parts, { type: 'video/webm' }));
  $('gl').hidden = true; v.hidden = false; // both are blocks by the style sheet
  $('gl').style.display = 'none';
  await v.play();
  await sleep(SECONDS * 1000);
  const q = v.getVideoPlaybackQuality();
  v.pause();
  v.style.display = 'none';
  $('gl').style.display = 'block';
  must(q.totalVideoFrames - q.droppedVideoFrames > 15, 'pictures: ' + (q.totalVideoFrames - q.droppedVideoFrames));
  return `${q.totalVideoFrames} pictures, ${q.droppedVideoFrames} dropped`;
}

(async () => {
  link.open();
  await trial(run + '-picture', picture);
  await trial(run + '-rate', rate, 60000);
  const draw = heavy();
  await trial(run + '-shown', () => frames(draw), 60000);
  await trial(run + '-scroll', scrolled, 60000);
  await trial(run + '-video', video, 60000);
  await trial(run + '-again', picture);
  stage('gl done');
  if (then === 'close') { await sleep(500); close(); }
})();
