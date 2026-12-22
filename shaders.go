package main

// 全部 GLSL。着色器统一使用 gl_VertexID 铺满视口，片段着色器用
// gl_FragCoord（转换为左上角原点的像素坐标）来定位，便于做 SDF 计算。

const vsFullscreen = `#version 330 core
void main() {
    // 0,1,2,3 → (-1,-1) (1,-1) (-1,1) (1,1)，TRIANGLE_STRIP 正好铺满 clip space
    vec2 p = vec2((gl_VertexID == 1 || gl_VertexID == 3) ? 1.0 : -1.0,
                  (gl_VertexID >= 2) ? 1.0 : -1.0);
    gl_Position = vec4(p, 0.0, 1.0);
}`

const fsVideo = `#version 330 core
out vec4 fragColor;
uniform sampler2D uScene;
uniform vec2 uRes;
uniform vec4 uRect;      // 内容矩形（左上角原点）
uniform vec4 uUV;        // 贴图取样范围 (u0, vTop, u1, vBottom)
uniform float uRadius;   // 圆角
float sdRR(vec2 p, vec2 b, float r) {
    vec2 q = abs(p) - b + r;
    return min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
}
void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 t = (p - uRect.xy) / max(uRect.zw - uRect.xy, vec2(1.0));
    vec2 uv = vec2(mix(uUV.x, uUV.z, t.x), mix(uUV.y, uUV.w, t.y));
    vec2 hs = (uRect.zw - uRect.xy) * 0.5;
    float d = sdRR(p - (uRect.xy + uRect.zw) * 0.5, hs, uRadius);
    float a = clamp(0.5 - d, 0.0, 1.0);   // 1px 抗锯齿
    fragColor = vec4(texture(uScene, uv).rgb, a);
}`

// 音频模式背景：深色纵向渐变 + 中心柔光，跟液态玻璃控制栏搭配
const fsAudioBg = `#version 330 core
out vec4 fragColor;
uniform vec2 uRes;
void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y) / uRes;  // 0..1，左上原点
    vec3 top = vec3(0.080, 0.100, 0.155);
    vec3 bot = vec3(0.028, 0.032, 0.044);
    vec3 col = mix(top, bot, smoothstep(0.0, 1.0, p.y));
    float aspect = uRes.x / max(uRes.y, 1.0);
    vec2 q = (p - vec2(0.5, 0.42)) * vec2(aspect, 1.0);
    col += vec3(0.10, 0.145, 0.235) * exp(-dot(q, q) * 5.5);
    col += vec3(0.07, 0.09, 0.13) * smoothstep(0.25, 0.0, p.y);
    fragColor = vec4(col, 1.0);
}`

// ---------------------------------------------------------------------------
// 液态玻璃（Liquid Glass）
//
// 按真实光学计算，没有"观感旋钮"：
//   1. 玻璃是给定剖面的实体——圆角厚板（侧面竖直、顶面用半径 B 的圆弧收边）
//      或球冠（按钮）。顶面高度 h(x,y) 就是该点玻璃厚度，法线由它数值微分得到。
//   2. 视线沿 -z 以 Snell 定律在顶面折射进入玻璃，在玻璃内沿折射方向走到
//      平坦底面，横向位移 = 折射方向 × 光程。这就是平板玻璃真实的侧移
//      (walk-off)，透镜成像也由它产生，没有任何人为放大系数。
//   3. 三个通道用三种真实折射率（BK7 玻璃在 656/589/486nm 的 1.5145/1.5187/
//      1.5254），色散是波长差异的必然结果，不是调出来的。
//   4. Beer-Lambert：光在玻璃内走过 L 后按 exp(-σ·L) 衰减。
//   5. Fresnel（Schlick, n=1.52）：掠射时反射率趋于 1，断面亮边由它自然产生，
//      不需要额外描边。
//   6. 粗糙度只影响玻璃内部的散射半径。
// ---------------------------------------------------------------------------

const fsGlass = `#version 330 core
out vec4 fragColor;

uniform vec2      uRes;
uniform sampler2D uScene;
uniform vec4      uRect;        // x0,y0,x1,y1（左上角为原点）
uniform float     uRadius;      // 圆角半径
uniform float     uThickness;   // 最大厚度（px）
uniform float     uBevel;       // 边缘倒角半径（px）
uniform float     uDome;        // 顶面拱高（px，沿高度方向）
uniform float     uIorR;        // 656nm
uniform float     uIorG;        // 589nm
uniform float     uIorB;        // 486nm
uniform vec3      uSigma;       // 吸收系数 (1/px)
uniform float     uSceneDepth;  // 画面与玻璃背面的距离（px）
uniform float     uRough;       // 粗糙度 0..1
uniform float     uOpacity;
uniform int       uShape;       // 0 = 圆角厚板, 1 = 球冠
uniform vec4      uRipples[4];  // xy=中心, z=半径, w=振幅
uniform int       uRippleCount;

const vec3 VIEW = vec3(0.0, 0.0, -1.0);

float sdRound(vec2 p, vec2 hs, float r) {
    vec2 q = abs(p) - hs + vec2(r);
    return min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
}

// 厚度场 h(x,y)：玻璃在该点的实际厚度（px）
float thicknessAt(vec2 p, vec2 c, vec2 hs, float rr) {
    float h;
    if (uShape == 1) {
        // 球冠：h = H·sqrt(1-(r/R)²)，边缘厚度为 0、法线趋于水平
        float R = min(hs.x, hs.y);
        float t = length(p - c) / max(R, 1.0);
        h = uThickness * sqrt(max(1.0 - t * t, 0.0));
    } else {
        float d = -sdRound(p - c, hs, rr);
        float B = max(uBevel, 1.0);
        if (d <= 0.0) {
            h = 0.0;
        } else if (d < B) {
            float a = d - B;
            h = (uThickness - B) + sqrt(max(B * B - a * a, 0.0));
        } else {
            h = uThickness;
        }
        // 顶面整体微凸（圆柱面，沿高度方向）
        float q = clamp(abs(p.y - c.y) / max(hs.y, 1.0), 0.0, 1.0);
        h += uDome * (1.0 - q * q);
    }
    for (int i = 0; i < 4; i++) {
        if (i >= uRippleCount) break;
        vec4 rp = uRipples[i];
        float d2 = dot(p - rp.xy, p - rp.xy);
        h += rp.w * exp(-d2 / max(rp.z * rp.z, 1e-3));
    }
    return max(h, 0.0);
}

vec3 sampleScene(vec2 uv) { return texture(uScene, uv).rgb; }

void main() {
    vec2 p  = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 c  = (uRect.xy + uRect.zw) * 0.5;
    vec2 hs = (uRect.zw - uRect.xy) * 0.5;
    float rr = min(uRadius, min(hs.x, hs.y));

    float sd = (uShape == 1)
        ? length(p - c) - min(hs.x, hs.y)
        : sdRound(p - c, hs, rr);
    float cov = clamp(0.5 - sd / 1.5, 0.0, 1.0);
    if (cov <= 0.0) discard;

    // 顶面法线（左上角坐标系，y 向下）
    float eps = 1.0;
    float hx = thicknessAt(p + vec2(eps, 0.0), c, hs, rr) - thicknessAt(p - vec2(eps, 0.0), c, hs, rr);
    float hy = thicknessAt(p + vec2(0.0, eps), c, hs, rr) - thicknessAt(p - vec2(0.0, eps), c, hs, rr);
    vec3 N = normalize(vec3(-hx / (2.0 * eps), hy / (2.0 * eps), 1.0));

    float h = thicknessAt(p, c, hs, rr);

    // 三个波长分别折射：Snell 定律，n 用真实色散值
    vec3 dR = refract(VIEW, N, 1.0 / uIorR);
    vec3 dG = refract(VIEW, N, 1.0 / uIorG);
    vec3 dB = refract(VIEW, N, 1.0 / uIorB);

    // 光程：玻璃内走 h/(-d.z)；出射后还在玻璃与画面之间的距离里继续偏折
    float lR = h / max(-dR.z, 0.05);
    float lG = h / max(-dG.z, 0.05);
    float lB = h / max(-dB.z, 0.05);
    float sR = (h + uSceneDepth) / max(-dR.z, 0.05);
    float sG = (h + uSceneDepth) / max(-dG.z, 0.05);
    float sB = (h + uSceneDepth) / max(-dB.z, 0.05);

    float lMax = max(max(lR, lG), lB);
    if (lMax < 1e-2) lMax = 1e-2;

    vec2 uv0 = vec2(p.x / uRes.x, 1.0 - p.y / uRes.y);
    vec2 oR = dR.xy * sR / uRes;
    vec2 oG = dG.xy * sG / uRes;
    vec2 oB = dB.xy * sB / uRes;

    vec3 refr;
    refr.r = sampleScene(uv0 - oR).r;
    refr.g = sampleScene(uv0 - oG).g;
    refr.b = sampleScene(uv0 - oB).b;

    // 玻璃内部的散射：半径 = 粗糙度 × 光程
    if (uRough > 0.001) {
        float rad = uRough * lMax * 0.35;
        vec3 acc = refr;
        for (int i = 0; i < 8; i++) {
            float a = 6.2831853 * float(i) / 8.0;
            vec2 o = vec2(cos(a), sin(a)) * rad / uRes;
            acc += sampleScene(uv0 - oG + o) * 0.75;
        }
        acc /= 7.0;
        refr = mix(refr, acc, 0.5);
    }

    // Beer-Lambert 吸收（按各自光程）
    vec3 att = exp(-uSigma * vec3(lR, lG, lB));
    vec3 col = refr * att;

    // Fresnel：n 取中间波长的值
    float cosT = clamp(dot(N, -VIEW), 0.0, 1.0);
    float F0 = pow((uIorG - 1.0) / (uIorG + 1.0), 2.0);
    float F = F0 + (1.0 - F0) * pow(1.0 - cosT, 5.0);

    // 环境光：室内柔光箱（天光渐变 + 两道灯条），只是照明，不改变几何
    vec3 R = reflect(VIEW, N);
    vec3 env = mix(vec3(0.045, 0.05, 0.062), vec3(0.36, 0.40, 0.46),
                   smoothstep(-0.4, 0.85, R.y));
    env += vec3(1.0, 0.99, 0.96) * pow(max(dot(R, normalize(vec3(-0.45, 0.62, 0.65))), 0.0), 26.0) * 1.7;
    col += env * F;

    // 两盏灯的镜面高光（Blinn-Phong，用粗糙度决定高光宽度）
    float shin = mix(260.0, 24.0, clamp(uRough, 0.0, 1.0));
    float s1 = pow(max(dot(R, normalize(vec3(-0.35, 0.78, 0.52))), 0.0), shin);
    float s2 = pow(max(dot(R, normalize(vec3(0.58, 0.30, 0.76))), 0.0), shin * 1.6);
    col += vec3(1.0) * (s1 * 0.5 + s2 * 0.22);

    fragColor = vec4(col, cov * uOpacity);
}`
// ---------------------------------------------------------------------------
// 圆形/圆角实体（进度条、按钮底、命中高亮）
// ---------------------------------------------------------------------------

const fsRoundRect = `#version 330 core
out vec4 fragColor;
uniform vec2  uRes;
uniform vec4  uRect;
uniform float uRadius;
uniform vec4  uColor;
uniform float uOpacity;
void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 c = (uRect.xy + uRect.zw) * 0.5;
    vec2 hs = (uRect.zw - uRect.xy) * 0.5;
    float r = min(uRadius, min(hs.x, hs.y));
    vec2 q = abs(p - c) - hs + vec2(r);
    float d = min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
    float a = clamp(0.5 - d / 1.2, 0.0, 1.0);
    fragColor = vec4(uColor.rgb, uColor.a * a * uOpacity);
}`

// ---------------------------------------------------------------------------
// 图标（播放/暂停、关闭、最大化等），SDF 绘制，任意分辨率都锐利
// ---------------------------------------------------------------------------

const fsIcon = `#version 330 core
out vec4 fragColor;
uniform vec2  uRes;
uniform vec4  uBox;      // 图标外框（左上角原点，px）
uniform int   uMode;     // 0 三角 1 暂停 2 关闭 3 最小化 4 最大化 5 还原 6 勾 7 拖动条 8 音符
uniform vec4  uColor;
uniform float uOpacity;

// 局部坐标：以 uBox 为中心、按短边归一化到 [-1,1]
float sdSeg(vec2 p, vec2 a, vec2 b, float w) {
    vec2 pa = p - a, ba = b - a;
    float h = clamp(dot(pa, ba) / dot(ba, ba), 0.0, 1.0);
    return length(pa - ba * h) - w;
}
float sdBox(vec2 p, vec2 b) {
    vec2 d = abs(p) - b;
    return length(max(d, 0.0)) + min(max(d.x, d.y), 0.0);
}
float sdTriangle(vec2 p, vec2 p0, vec2 p1, vec2 p2) {
    vec2 e0 = p1 - p0, e1 = p2 - p1, e2 = p0 - p2;
    vec2 v0 = p - p0, v1 = p - p1, v2 = p - p2;
    vec2 pq0 = v0 - e0 * clamp(dot(v0, e0) / dot(e0, e0), 0.0, 1.0);
    vec2 pq1 = v1 - e1 * clamp(dot(v1, e1) / dot(e1, e1), 0.0, 1.0);
    vec2 pq2 = v2 - e2 * clamp(dot(v2, e2) / dot(e2, e2), 0.0, 1.0);
    float s = sign(e0.x * e2.y - e0.y * e2.x);
    vec2 d0 = vec2(dot(pq0, pq0), s * (v0.x * e0.y - v0.y * e0.x));
    vec2 d1 = vec2(dot(pq1, pq1), s * (v1.x * e1.y - v1.y * e1.x));
    vec2 d2 = vec2(dot(pq2, pq2), s * (v2.x * e2.y - v2.y * e2.x));
    vec2 d = min(min(d0, d1), d2);
    return -sqrt(d.x) * sign(d.y);
}

void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 c = (uBox.xy + uBox.zw) * 0.5;
    float s = min(uBox.z - uBox.x, uBox.w - uBox.y) * 0.5;
    vec2 q = (p - c) / s;   // 归一化到 [-1,1]

    float d = 1e9;
    if (uMode == 0) {                       // 播放三角
        d = sdTriangle(q, vec2(-0.46, -0.62), vec2(0.58, 0.0), vec2(-0.46, 0.62)) - 0.02;
    } else if (uMode == 1) {                // 暂停：两条圆角竖条
        d = min(sdBox(q - vec2(-0.28, 0.0), vec2(0.115, 0.52)),
                sdBox(q - vec2(0.28, 0.0), vec2(0.115, 0.52))) - 0.03;
    } else if (uMode == 2) {                // 关闭 X
        d = min(sdSeg(q, vec2(-0.5, -0.5), vec2(0.5, 0.5), 0.13),
                sdSeg(q, vec2(-0.5, 0.5), vec2(0.5, -0.5), 0.13));
    } else if (uMode == 3) {                // 最小化
        d = sdSeg(q, vec2(-0.45, 0.0), vec2(0.45, 0.0), 0.10);
    } else if (uMode == 4) {                // 最大化
        vec2 aq = abs(q) - 0.42;
        d = abs(max(aq.x, aq.y)) - 0.09;
    } else if (uMode == 5) {                // 还原（两个方框）
        vec2 a1 = abs(q + vec2(0.10, 0.10)) - 0.34;
        vec2 a2 = abs(q - vec2(0.16, 0.16)) - 0.28;
        d = min(abs(max(a1.x, a1.y)), abs(max(a2.x, a2.y))) - 0.065;
    } else if (uMode == 6) {                // 勾
        d = min(sdSeg(q, vec2(-0.45, 0.05), vec2(-0.12, 0.40), 0.11),
                sdSeg(q, vec2(-0.12, 0.40), vec2(0.48, -0.42), 0.11));
    } else if (uMode == 7) {                // 拖动条（进度条默认位）
        d = sdSeg(q, vec2(-0.7, 0.0), vec2(0.7, 0.0), 0.16);
    } else {                                // 音符（音频模式）
        // 两个略扁的音符头
        vec2 h1 = (q - vec2(-0.34, 0.46)) / vec2(0.255, 0.195);
        vec2 h2 = (q - vec2(0.22, 0.37)) / vec2(0.255, 0.195);
        float d1 = (length(h1) - 1.0) * 0.195;
        float d2 = (length(h2) - 1.0) * 0.195;
        // 两根符干 + 顶部斜横梁
        float s1 = sdSeg(q, vec2(-0.12, 0.46), vec2(-0.12, -0.42), 0.072);
        float s2 = sdSeg(q, vec2(0.44, 0.37), vec2(0.44, -0.51), 0.072);
        float bm = sdSeg(q, vec2(-0.12, -0.40), vec2(0.44, -0.49), 0.095);
        d = min(min(min(d1, d2), min(s1, s2)), bm) - 0.015;
    }

    float a = clamp(0.5 - d * s / 1.2, 0.0, 1.0);
    fragColor = vec4(uColor.rgb, uColor.a * a * uOpacity);
}`

// ---------------------------------------------------------------------------
// 文字（单通道图集）
// ---------------------------------------------------------------------------

const fsText = `#version 330 core
out vec4 fragColor;
uniform vec2      uRes;
uniform sampler2D uTex;
uniform vec4      uBox;    // 目标矩形
uniform vec4      uColor;
uniform float     uOpacity;
uniform float     uShadow;
void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 t = (p - uBox.xy) / (uBox.zw - uBox.xy);
    float a = texture(uTex, t).r * uColor.a * uOpacity;
    fragColor = vec4(uColor.rgb, a);
}`

// 文字阴影走单独一趟：同一图集，偏移一点点、低透明度
const fsTextShadow = `#version 330 core
out vec4 fragColor;
uniform vec2      uRes;
uniform sampler2D uTex;
uniform vec4      uBox;
uniform float     uOpacity;
void main() {
    vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y);
    vec2 t = (p - uBox.xy) / (uBox.zw - uBox.xy);
    float a = texture(uTex, t).r;
    a = smoothstep(0.0, 1.0, a) * 0.55;
    fragColor = vec4(0.0, 0.0, 0.0, a * uOpacity);
}`

// 窗口投影：单个 SDF 圆角矩形 + 高斯衰减，一次画完，没有分层色阶
const fsShadow = `
#version 330 core
out vec4 fragColor;
uniform vec2  uWin;      // 整个窗口像素尺寸
uniform vec4  uRect;     // 内容矩形（窗口坐标，左上原点）
uniform float uRadius;   // 内容圆角
uniform float uBlur;     // 柔化半径（px）
uniform float uAlpha;    // 峰值不透明度
uniform vec2  uOffset;   // 投影偏移（通常向下）
uniform vec2  uOrigin;   // 坐标原点（整窗时 0，内容区时 = 留白）

float sdRR(vec2 p, vec2 b, float r) {
    vec2 q = abs(p) - b + r;
    return min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
}

void main() {
    vec2 p = vec2(gl_FragCoord.x - uOrigin.x, uWin.y - (gl_FragCoord.y - uOrigin.y));
    vec2 hs = (uRect.zw - uRect.xy) * 0.5;
    vec2 c  = (uRect.xy + uRect.zw) * 0.5 + uOffset;
    float d = sdRR(p - c, hs, uRadius);
    float t  = max(d, 0.0) / uBlur;
    float t2 = max(d, 0.0) / (uBlur * 2.6);
    float a = exp(-0.5 * t * t) * 0.62 + exp(-0.5 * t2 * t2) * 0.38;
    fragColor = vec4(0.0, 0.0, 0.0, a * uAlpha);
}
`