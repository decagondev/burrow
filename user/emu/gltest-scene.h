/* gltest-scene.h - what gltest.c draws: the ring, the glass before it, and
 * their shaders. scene() after a context is current, then draw(). Part of
 * gltest.c only: it uses its die() and its headers. Docs: ADR-0023. */
enum { AROUND = 96, ACROSS = 48 };

static GLuint program, mesh, pane;
static GLint uTurn, uGlass, uAspect;

static const char *VERTEX =
    "attribute vec3 at; attribute vec3 out_; attribute vec2 uv; uniform float turn; uniform float aspect; uniform mediump float glass;\n"
    "varying vec3 n; varying vec2 t;\n"
    "void main() {\n"
    "  float c = cos(turn), s = sin(turn), d = 0.8, e = 0.6;\n"
    "  mat3 y = mat3(c, 0., -s, 0., 1., 0., s, 0., c), x = mat3(1., 0., 0., 0., d, e, 0., -e, d);\n"
    "  vec3 p = glass > 0.5 ? at : x * (y * at);\n"
    "  n = x * (y * out_); t = uv;\n"
    "  gl_Position = vec4(p.x * aspect, p.y, p.z * 0.4, 1.0 - p.z * 0.25);\n"
    "}\n";
static const char *FRAGMENT =
    "precision mediump float; varying vec3 n; varying vec2 t; uniform float glass;\n"
    "void main() {\n"
    "  if (glass > 0.5) { gl_FragColor = vec4(0.1, 0.5, 0.9, 0.45); return; }\n"
    "  float light = 0.25 + 0.75 * max(0.0, dot(normalize(n), vec3(0.4, 0.6, -0.69)));\n"
    "  float odd = mod(floor(t.x) + floor(t.y), 2.0);\n"
    "  gl_FragColor = vec4(mix(vec3(0.95, 0.75, 0.2), vec3(0.6, 0.15, 0.1), odd) * light, 1.0);\n"
    "}\n";

static GLuint shader(GLenum kind, const char *text) {
    GLuint s = glCreateShader(kind);
    GLint ok;
    glShaderSource(s, 1, &text, NULL);
    glCompileShader(s);
    glGetShaderiv(s, GL_COMPILE_STATUS, &ok);
    if (!ok) {
        char log[500] = "";
        glGetShaderInfoLog(s, sizeof log, NULL, log);
        printf("gltest: %s\n", log);
        die("a shader");
    }
    return s;
}

/* ring fills v with a torus of triangles: place, normal, chequer. */
static int ring(float *v) {
    static const int corner[6][2] = {{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}};
    int n = 0;
    for (int i = 0; i < AROUND; i++)
        for (int j = 0; j < ACROSS; j++)
            for (int k = 0; k < 6; k++) {
                float u = (float)(i + corner[k][0]) / AROUND, w = (float)(j + corner[k][1]) / ACROSS;
                float a = u * 6.2831853f, b = w * 6.2831853f, r = 0.55f + 0.22f * cosf(b);
                float p[8] = {r * cosf(a), 0.22f * sinf(b), r * sinf(a), cosf(b) * cosf(a), sinf(b), cosf(b) * sinf(a), u * 24, w * 12};
                memcpy(v + 8 * n++, p, sizeof p);
            }
    return n;
}
static GLuint buffer(const void *data, size_t bytes) {
    GLuint b;
    glGenBuffers(1, &b);
    glBindBuffer(GL_ARRAY_BUFFER, b);
    glBufferData(GL_ARRAY_BUFFER, (GLsizeiptr)bytes, data, GL_STATIC_DRAW);
    return b;
}
static void scene(void) {
    static float v[AROUND * ACROSS * 6 * 8];
    static const float glass[4][8] = {{-0.2f, -0.9f, -0.95f}, {0.9f, -0.9f, -0.95f}, {-0.2f, 0.5f, -0.95f}, {0.9f, 0.5f, -0.95f}};
    program = glCreateProgram();
    glAttachShader(program, shader(GL_VERTEX_SHADER, VERTEX));
    glAttachShader(program, shader(GL_FRAGMENT_SHADER, FRAGMENT));
    glBindAttribLocation(program, 0, "at");
    glBindAttribLocation(program, 1, "out_");
    glBindAttribLocation(program, 2, "uv");
    glLinkProgram(program);
    GLint ok;
    glGetProgramiv(program, GL_LINK_STATUS, &ok);
    if (!ok) die("linking the shaders");
    uTurn = glGetUniformLocation(program, "turn");
    uGlass = glGetUniformLocation(program, "glass");
    uAspect = glGetUniformLocation(program, "aspect");
    ring(v);
    mesh = buffer(v, sizeof v);
    pane = buffer(glass, sizeof glass);
}
static void part(GLuint b, GLenum kind, int n) {
    glBindBuffer(GL_ARRAY_BUFFER, b);
    for (GLuint i = 0; i < 3; i++) {
        glEnableVertexAttribArray(i);
        glVertexAttribPointer(i, i == 2 ? 2 : 3, GL_FLOAT, GL_FALSE, 32, (void *)(uintptr_t)(i * 12));
    }
    glDrawArrays(kind, 0, n);
}
static void draw(int w, int h, float turn) {
    glViewport(0, 0, w, h);
    glClearColor(0.08f, 0.1f, 0.14f, 1);
    glClear(GL_COLOR_BUFFER_BIT | GL_DEPTH_BUFFER_BIT);
    glUseProgram(program);
    glUniform1f(uTurn, turn);
    glUniform1f(uAspect, (float)h / (float)w);
    glUniform1f(uGlass, 0);
    glEnable(GL_DEPTH_TEST);
    part(mesh, GL_TRIANGLES, AROUND * ACROSS * 6);
    glEnable(GL_BLEND);
    glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
    glUniform1f(uGlass, 1);
    part(pane, GL_TRIANGLE_STRIP, 4);
    glDisable(GL_BLEND);
    if (glGetError() != GL_NO_ERROR) die("drawing");
}
