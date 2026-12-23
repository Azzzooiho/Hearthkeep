// SPDX-License-Identifier: AGPL-3.0-or-later

// A fire drawn by the graphics chip. It is small on purpose (the browser
// scales it up), runs at 30 pictures a second at most, stops in hidden
// tabs and off screen, and stands still under "reduce motion".

const vertex = 'attribute vec2 a;void main(){gl_Position=vec4(a,0,1);}'

// r: size, t: time in seconds, p: how strongly it burns, 0 to 1.
const fragment = `precision mediump float;uniform vec2 r;uniform float t,p;
float h(vec2 v){return fract(sin(dot(v,vec2(127.1,311.7)))*43758.5453);}
float n(vec2 v){vec2 i=floor(v),f=fract(v);f=f*f*(3.-2.*f);return mix(mix(h(i),h(i+vec2(1,0)),f.x),mix(h(i+vec2(0,1)),h(i+vec2(1,1)),f.x),f.y);}
float fb(vec2 v){return n(v)*.55+n(v*2.1+3.7)*.28+n(v*4.3+9.1)*.17;}
float tongue(vec2 q,float s,float ht,float w){
  float y=q.y/ht; if(y<-.05||y>1.)return 0.;
  float k=fb(vec2(q.x*2.6+s*3.1,q.y*2.4-t*(1.25+s*.13)+s*11.));
  float x=q.x+(k-.5)*.75*y+sin(t*1.7+s*4.+y*3.2)*.05*y;
  float shape=w*pow(1.-y,.8)*(.45+.55*smoothstep(0.,.28,y));
  float d=1.-abs(x)/max(shape,.001);
  return max(d,0.)*(.62+.75*k)*smoothstep(-.05,.05,y);}
void main(){
  vec2 u=gl_FragCoord.xy/r; vec2 q=vec2((u.x-.5)*2.,u.y-.06);
  float f=0.,ht=.22+.72*p,w=.16+.2*p;
  f+=tongue(q,0.,ht,w*1.15);
  f+=tongue(q-vec2(-.26-.08*p,0.),1.,ht*.74,w*.85)*step(.12,p);
  f+=tongue(q-vec2(.27+.08*p,0.),2.,ht*.8,w*.85)*step(.12,p);
  f+=tongue(q-vec2(-.5,0.),3.,ht*.5,w*.7)*smoothstep(.3,.6,p);
  f+=tongue(q-vec2(.52,0.),4.,ht*.46,w*.7)*smoothstep(.3,.6,p);
  f*=smoothstep(.02,.16,p);
  float bed=exp(-pow(q.x/.62,4.))*exp(-pow((q.y-.02)/.07,2.))*(.35+.65*fb(vec2(q.x*9.,q.y*14.+t*.3)))*(1.15+.2*p);
  float sp=0.;
  for(int i=0;i<9;i++){float s=float(i);float l=fract(t*(.16+.05*h(vec2(s,2.)))+h(vec2(s,7.)));
    vec2 c=vec2((h(vec2(s,floor(t*(.16+.05*h(vec2(s,2.)))+h(vec2(s,7.)))))-.5)*.9+sin(l*9.+s)*.07,l*(.35+.65*p));
    vec2 e=(q-c)*vec2(r.x/r.y*.5,1.);sp+=smoothstep(.011,.002,length(e))*(1.-l)*smoothstep(.05,.3,p);}
  float v=clamp(f*1.15,0.,1.6);
  vec3 col=mix(vec3(.62,.09,.02),vec3(.96,.36,.05),smoothstep(.05,.45,v));
  col=mix(col,vec3(1.,.72,.2),smoothstep(.4,.85,v)); col=mix(col,vec3(1.,.95,.74),smoothstep(.85,1.35,v));
  float a=smoothstep(.02,.32,v);
  col=col*a+vec3(1.,.33,.06)*bed+vec3(1.,.7,.3)*sp; a=clamp(a+bed*.9+sp,0.,1.);
  gl_FragColor=vec4(col,a);}`

export interface Fire {
  /** How strongly it burns: 0.03 is embers, 1 is a big fire. */
  set(strength: number): void
  stop(): void
}

/** Lights a fire on a canvas, or returns null where the browser cannot. */
export function lightFire(canvas: HTMLCanvasElement, strength: number): Fire | null {
  const gl = canvas.getContext('webgl', { alpha: true, premultipliedAlpha: true, antialias: false })
  const program = gl?.createProgram()
  if (!gl || !program) return null
  for (const [type, source] of [
    [gl.VERTEX_SHADER, vertex],
    [gl.FRAGMENT_SHADER, fragment],
  ] as const) {
    const shader = gl.createShader(type)
    if (!shader) return null
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
  }
  gl.bindAttribLocation(program, 0, 'a')
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return null
  gl.useProgram(program)
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW)
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0)
  const size = gl.getUniformLocation(program, 'r')
  const clock = gl.getUniformLocation(program, 't')
  const power = gl.getUniformLocation(program, 'p')

  const still = window.matchMedia('(prefers-reduced-motion: reduce)')
  let want = strength
  let now = strength
  let flare = 0
  let time = 8
  let last = 0
  let frame = 0
  let onScreen = true
  const draw = () => {
    gl.viewport(0, 0, canvas.width, canvas.height)
    gl.uniform2f(size, canvas.width, canvas.height)
    gl.uniform1f(clock, time)
    gl.uniform1f(power, Math.min(1.1, now + flare))
    gl.drawArrays(gl.TRIANGLES, 0, 3)
  }
  const tick = (ms: number) => {
    frame = requestAnimationFrame(tick)
    if (ms - last < 32) return
    const step = Math.min(0.1, (ms - last) / 1000)
    last = ms
    time += step
    now += (want - now) * Math.min(1, step * 1.6)
    flare *= Math.exp(-step * 1.4)
    draw()
  }
  const go = () => {
    cancelAnimationFrame(frame)
    if (still.matches) {
      now = want
      draw()
    } else if (!document.hidden && onScreen) {
      frame = requestAnimationFrame(tick)
    }
  }
  const seen = new IntersectionObserver(([e]) => {
    onScreen = e?.isIntersecting ?? true
    go()
  })
  seen.observe(canvas)
  document.addEventListener('visibilitychange', go)
  still.addEventListener('change', go)
  go()
  return {
    set(s) {
      // It leaps up for a moment when somebody arrives.
      if (s > want && !still.matches) flare = Math.min(0.35, flare + 0.22)
      want = s
      if (still.matches) go()
    },
    stop() {
      cancelAnimationFrame(frame)
      seen.disconnect()
      document.removeEventListener('visibilitychange', go)
      still.removeEventListener('change', go)
    },
  }
}
