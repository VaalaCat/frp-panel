import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"

const baseUrl = (process.env.DOCS_VERIFY_URL || getArgValue("--url") || "http://127.0.0.1:4186/frp-panel").replace(/\/$/, "")
const session = process.env.DOCS_VERIFY_SESSION || `docs-verify-${process.pid}`
const storyboardScenes = new Set([
  "iso-services", "iso-install", "iso-ports", "iso-private-access",
  "iso-wireguard", "iso-subnets", "iso-workers", "iso-architecture", "iso-migration", "iso-master",
])

function getArgValue(flag) {
  const index = process.argv.indexOf(flag)
  return index >= 0 ? process.argv[index + 1] : undefined
}

function browser(args) {
  const output = execFileSync("agent-browser", ["--session", session, ...args], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  })
  return output.trim()
}

function browserJson(args) {
  const raw = browser([...args, "--json"])
  const parsed = JSON.parse(raw)
  assert.equal(parsed.success, true, `agent-browser failed for ${args.join(" ")}: ${raw}`)
  return parsed.data
}

function evalPage(expression) {
  const raw = browser(["eval", expression])
  return JSON.parse(raw)
}

function clearErrors() {
  browser(["errors", "--clear"])
  browser(["console", "--clear"])
}

function assertNoPageErrors(context) {
  const errData = browserJson(["errors"])
  assert.equal(errData.errors.length, 0, `${context}: expected 0 JS errors, got ${JSON.stringify(errData.errors)}`)
  const consoleData = browserJson(["console"])
  const badConsole = (consoleData.messages || []).filter(
    (msg) =>
      msg.type === "error" ||
      /\[Vue warn\]/i.test(msg.text || ""),
  )
  assert.equal(
    badConsole.length,
    0,
    `${context}: expected 0 console errors/Vue warnings, got ${JSON.stringify(badConsole)}`,
  )
}

function openRoute(routePath, waitMs = 450) {
  const normalized = routePath.startsWith("/") ? routePath : `/${routePath}`
  browser(["open", `${baseUrl}${normalized}`])
  browser(["wait", String(waitMs)])
}

function checkImages(context) {
  const images = evalPage(`(async () => {
    const images = Array.from(document.images);
    for (const img of images) img.loading = 'eager';
    await Promise.allSettled(images.map(img => img.decode()));
    return images.map(img => ({
      src: img.currentSrc || img.src,
      loaded: img.complete && img.naturalWidth > 0,
      inArticle: !!img.closest('.doc-content'),
    }));
  })()`)
  assert.deepEqual(images.filter(img => !img.loaded).map(img => img.src), [], `${context}: broken images found`)
  assert.deepEqual(
    images.map(img => img.src).filter(src => /(?:gateways|connectors|nodes)\.png(?:[?#]|$)/.test(src)),
    [], `${context}: removed screenshot still referenced`,
  )
  return images.filter(img => img.inArticle).map(img => new URL(img.src).pathname)
}

function checkNoHorizontalOverflow(context) {
  const metrics = evalPage(`(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))()`)
  assert.ok(
    metrics.scrollWidth <= metrics.clientWidth,
    `${context}: horizontal overflow (${metrics.scrollWidth} > ${metrics.clientWidth})`,
  )
}

// 页头在首屏里讲本页主题，正文不再重复放同一动画。
function checkDocHeader(context, reducedMotion = false) {
  const state = evalPage(`(() => {
    const article = document.querySelector('.doc-article');
    const figure = article?.querySelector('.scene-figure--band');
    const canvas = figure?.querySelector('.scene-canvas');
    const svg = canvas?.querySelector('svg.scene-drawing');
    const title = article?.querySelector('h1');
    const rect = figure?.getBoundingClientRect();
    const titleRect = title?.getBoundingClientRect();
    const animations = svg?.getAnimations({ subtree: true }) || [];
    return {
      count: article?.querySelectorAll('.scene-figure').length || 0,
      bandCount: document.querySelectorAll('.scene-figure--band').length,
      scene: figure?.dataset.scene,
      beforeTitle: !!(figure && title && (figure.compareDocumentPosition(title) & Node.DOCUMENT_POSITION_FOLLOWING)),
      width: rect?.width || 0, height: rect?.height || 0,
      titleVisible: !!titleRect && titleRect.bottom < innerHeight - 20,
      label: svg?.getAttribute('aria-label') || svg?.querySelector('title')?.textContent || '',
      controls: figure?.querySelectorAll('button, [data-step], .scene-steps').length || 0,
      playing: !!canvas?.classList.contains('is-playing'),
      tracks: animations.map(a => ({ running: a.playState === 'running', finite: Number.isFinite(a.currentTime) && Number.isFinite(a.startTime) })),
      shapes: svg?.querySelectorAll('path, circle, rect, line, ellipse, polygon, polyline').length || 0,
    };
  })()`)
  assert.equal(state.count, 1, `${context}: exactly one scene belongs at the article header`)
  assert.equal(state.bandCount, 1, `${context}: expected one band scene on the page`)
  assert.match(state.scene || "", /^iso-/, `${context}: header must use an Iso scene`)
  assert.equal(state.beforeTitle, true, `${context}: animation must precede the page title`)
  assert.ok(state.width > 200 && state.height >= 100 && state.height <= 350, `${context}: header must be visible without taking over the page`)
  assert.equal(state.titleVisible, true, `${context}: page title must remain in the first viewport`)
  assert.ok(state.label.trim().length > 0, `${context}: scene needs an accessible description`)
  assert.equal(state.controls, 0, `${context}: no player or step controls`)
  assert.ok(state.shapes > 0, `${context}: scene must contain an illustration`)
  if (reducedMotion) {
    assert.equal(state.playing, false, `${context}: reduced motion must stop playback`)
    assert.equal(state.tracks.length, 0, `${context}: reduced motion must cancel all tracks`)
  } else {
    assert.equal(state.playing, true, `${context}: visible page header should play`)
    assert.ok(state.tracks.length > 0, `${context}: page needs a real animated scene`)
    assert.ok(state.tracks.every(track => track.running && track.finite), `${context}: all page tracks must be running with valid timing`)
  }
  return state.scene
}

// 这些函数在浏览器中运行，检查 SVG 实际渲染的位置、线条和文字。
function inspectSceneSvg(svg, storyboard = false) {
  const svgRect = svg.getBoundingClientRect()
  const viewBox = svg.viewBox.baseVal
  const svgMatrix = svg.getScreenCTM()
  const viewBoxOrigin = new DOMPoint(viewBox.x, viewBox.y).matrixTransform(svgMatrix)
  const scaleX = Math.hypot(svgMatrix.a, svgMatrix.b)
  const scaleY = Math.hypot(svgMatrix.c, svgMatrix.d)
  const viewBoxRect = {
    left: viewBoxOrigin.x, top: viewBoxOrigin.y,
    right: viewBoxOrigin.x + viewBox.width * scaleX, bottom: viewBoxOrigin.y + viewBox.height * scaleY,
  }
  const textElements = Array.from(svg.querySelectorAll("text"))
  const definitionSelector = "defs, clipPath, mask, marker, pattern, symbol"
  const drawnText = textElements.filter(el => !el.closest(definitionSelector))
  const shapes = Array.from(svg.querySelectorAll("path, rect, circle, ellipse, line, polygon, polyline, image, use, foreignObject"))
    .filter(el => !el.closest(definitionSelector))
  const issues = new Set()

  function visible(element) {
    if (getComputedStyle(element).visibility !== "visible") return false
    for (let el = element; el !== svg.parentElement; el = el.parentElement) {
      const style = getComputedStyle(el)
      if (style.display === "none" || Number(style.opacity) === 0) return false
    }
    return true
  }

  function inset(outer, inner) {
    return Math.min(inner.left - outer.left, inner.top - outer.top,
      outer.right - inner.right, outer.bottom - inner.bottom)
  }

  function strokeRadius(shape, style, matrix) {
    if (style.stroke === "none" || Number(style.strokeOpacity) === 0) return 0
    const scale = style.vectorEffect === "non-scaling-stroke" ? 1
      : Math.max(Math.hypot(matrix.a, matrix.b), Math.hypot(matrix.c, matrix.d))
    return parseFloat(style.strokeWidth) * scale / 2
  }

  function intersectsPaint(label, shape, bounds, style, matrix) {
    const left = Math.max(label.left, bounds.left)
    const top = Math.max(label.top, bounds.top)
    const width = Math.min(label.right, bounds.right) - left
    const height = Math.min(label.bottom, bounds.bottom) - top
    if (width <= 0 || height <= 0) return false
    // 折线和多边形的外接框可能覆盖大片空白。只对交集内实际有填充或描边的点报错。
    const fill = style.fill !== "none" && Number(style.fillOpacity) > 0
    const stroke = style.stroke !== "none" && Number(style.strokeOpacity) > 0
    const inverse = matrix.inverse()
    const columns = Math.ceil(width * 2)
    const rows = Math.ceil(height * 2)
    for (let row = 0; row < rows; row++) {
      for (let col = 0; col < columns; col++) {
        const point = new DOMPoint(left + (col + 0.5) * width / columns,
          top + (row + 0.5) * height / rows).matrixTransform(inverse)
        if ((fill && shape.isPointInFill(point)) || (stroke && shape.isPointInStroke(point))) return true
      }
    }
    return false
  }

  function inspectFrame() {
    const texts = drawnText.filter(visible)
    if (!storyboard && texts.length > 1) issues.add(`${texts.length} visible text elements`)
    const paintedShapes = shapes.filter(visible).map(el => {
      const style = getComputedStyle(el)
      const matrix = el.getScreenCTM()
      const { left, top, right, bottom } = el.getBoundingClientRect()
      const stroke = strokeRadius(el, style, matrix)
      return { el, style, matrix, bounds: { left: left - stroke, top: top - stroke, right: right + stroke, bottom: bottom + stroke } }
    })
    // 等轴测分镜约留 12 个 SVG 单位，描边在窄屏会占用部分留白。
    const minimum = storyboard ? 8 : 14
    for (const { el, bounds } of paintedShapes) {
      // 用实际 viewBox 边界排除 SVG 容器为适应宽高比留下的空白。
      const padding = Math.min(
        (bounds.left - viewBoxRect.left) / scaleX, (viewBoxRect.right - bounds.right) / scaleX,
        (bounds.top - viewBoxRect.top) / scaleY, (viewBoxRect.bottom - bounds.bottom) / scaleY,
      )
      if (padding < minimum - 0.01) issues.add(`${el.tagName}.${el.getAttribute("class") || ""} has ${padding.toFixed(2)} SVG units of padding (expected ≥${minimum})`)
    }

    for (const el of texts) {
      const label = el.textContent.trim()
      if (!label) {
        issues.add("empty visible text element")
        continue
      }
      const bounds = el.getBoundingClientRect()
      const padding = inset(svgRect, bounds)
      if (padding < 8) issues.add(`“${label}” has ${padding.toFixed(2)}px SVG padding (expected ≥8px)`)

      if (storyboard && el.matches(".scene-face-text")) continue
      for (const shape of paintedShapes) {
        const { el: obstacle, style, matrix, bounds: obstacleBounds } = shape
        const candidate = obstacle.matches("path, rect") && !obstacle.matches(".scene-background, .iso-cursor-tag, [data-scene-background]")
        if (candidate && intersectsPaint(bounds, obstacle, obstacleBounds, style, matrix)) {
          issues.add(`“${label}” collides with ${obstacle.tagName}.${obstacle.getAttribute("class") || ""}`)
        }
      }
    }
  }

  inspectFrame()
  // 同步检查动画关键帧及其间隔中点，再恢复原来的播放起点。
  const tracks = svg.getAnimations({ subtree: true }).filter(animation =>
    animation.playState === "running" && animation.effect?.target?.hasAttribute("data-track"))
    .map(animation => ({ animation, startTime: animation.startTime, duration: animation.effect.getTiming().duration }))
  const offsets = Array.from(new Set(tracks.flatMap(({ animation }) =>
    animation.effect.getKeyframes().map(frame => frame.computedOffset)))).sort((a, b) => a - b)
  try {
    for (const [index, offset] of offsets.entries()) {
      const next = offsets[index + 1]
      for (const phase of next === undefined ? [offset] : [offset, (offset + next) / 2]) {
        for (const { animation, duration } of tracks) animation.currentTime = Math.min(phase, 0.999999) * duration
        inspectFrame()
      }
    }
  } finally {
    for (const { animation, startTime } of tracks) animation.startTime = startTime
  }
  return { textCount: textElements.length, issues: Array.from(issues) }
}

function checkHeaderDrawing(context, scene) {
  const storyboard = storyboardScenes.has(scene)
  const textLimit = storyboard ? 14 : 1
  const result = evalPage(`(async () => {
    await document.fonts.ready;
    return (${inspectSceneSvg})(document.querySelector('.scene-figure--band svg.scene-drawing'), ${storyboard});
  })()`)
  assert.ok(result.textCount <= textLimit, `${context}: header SVG has ${result.textCount} text elements (expected ≤${textLimit})`)
  assert.deepEqual(result.issues, [], `${context}: header SVG bounds or text collisions`)
  return result.textCount
}

// 从每条字幕的全亮区间取中点，按循环时间检查显示顺序。
function inspectCaptionPlayback(animations, captions, shownCaptions) {
  const tracks = animations.filter(animation => animation.playState === "running" && animation.effect?.target?.hasAttribute("data-track"))
    .map(animation => ({ animation, startTime: animation.startTime, duration: animation.effect.getTiming().duration }))
  const phases = []
  for (const caption of captions) {
    const track = tracks.find(({ animation }) => animation.effect.target === caption)
    const visibleOffsets = track?.animation.effect.getKeyframes()
      .filter(frame => Number(frame.opacity) === 1).map(frame => frame.computedOffset) || []
    if (visibleOffsets.length < 2) continue
    phases.push((Math.min(...visibleOffsets) + Math.max(...visibleOffsets)) / 2)
  }
  try {
    return phases.sort((a, b) => a - b).map(phase => {
      for (const { animation, duration } of tracks) animation.currentTime = phase * duration
      return shownCaptions()
    })
  } finally {
    for (const { animation, startTime } of tracks) animation.startTime = startTime
  }
}

function checkHomePillars(context, activeLayout, reducedMotion = false) {
  const otherLayout = activeLayout === "wide" ? "narrow" : "wide"
  const home = evalPage(`(() => {
    const figures = Array.from(document.querySelectorAll('.scene-figure--pillar'));
    const controls = document.querySelectorAll('.scene-figure button, [data-step], [data-finished], .scene-steps, .scene-playback-buttons').length;
    const playerText = figures.filter(figure => {
      const clone = figure.cloneNode(true);
      clone.querySelectorAll('svg, figcaption, .scene-captions').forEach(el => el.remove());
      return /暂停|播放|重播|\\b(Pause|Play|Replay)\\b/.test(clone.textContent || '');
    }).length;
    return { scenes: figures.map(figure => figure.dataset.scene), controls, playerText,
      reducedMotion: matchMedia('(prefers-reduced-motion: reduce)').matches };
  })()`)
  assert.equal(home.scenes.length, 3, `${context}: expected three pillar figures`)
  assert.equal(new Set(home.scenes).size, 3, `${context}: expected three distinct pillar scenes`)
  assert.equal(home.controls, 0, `${context}: scenes must not expose playback controls`)
  assert.equal(home.playerText, 0, `${context}: scenes must not contain player control text`)
  assert.equal(home.reducedMotion, reducedMotion, `${context}: unexpected motion preference`)

  for (const [index, scene] of home.scenes.entries()) {
    const figureQuery = `document.querySelectorAll('.scene-figure--pillar')[${index}]`
    evalPage(`(${figureQuery}.querySelector('.scene-layout--${activeLayout}')?.scrollIntoView({ block: 'center', behavior: 'instant' }), true)`)
    browser(["wait", "150"])
    const view = evalPage(`(async () => {
      await document.fonts.ready;
      const figure = ${figureQuery};
      function layout(name) {
        const matches = Array.from(figure.querySelectorAll('.scene-layout--' + name));
        const root = matches[0];
        const canvases = Array.from(root?.querySelectorAll('.scene-canvas') || []);
        if (root?.matches('.scene-canvas')) canvases.unshift(root);
        return { count: matches.length, root, canvas: canvases.length === 1 ? canvases[0] : null };
      }
      function playback(canvas) {
        return { playing: canvas.classList.contains('is-playing'),
          running: canvas.getAnimations({ subtree: true }).filter(a => a.playState === 'running').length };
      }
      const active = layout('${activeLayout}');
      const hidden = layout('${otherLayout}');
      const counts = [active.count, hidden.count];
      if (!active.canvas || !hidden.canvas) return { counts, hasCanvases: false };
      const style = getComputedStyle(active.canvas);
      const drawings = active.canvas.querySelectorAll('svg.scene-drawing');
      const svg = drawings.length === 1 ? drawings[0] : null;
      const svgRect = svg?.getBoundingClientRect();
      const visible = getComputedStyle(active.root).display !== 'none' &&
        style.display !== 'none' && style.visibility === 'visible' && Number(style.opacity) > 0 &&
        svgRect?.width > 0 && svgRect?.height > 0;
      const probe = document.createElement('span');
      active.canvas.append(probe);
      probe.style.color = 'var(--paper-raised)';
      const raised = getComputedStyle(probe).color;
      probe.style.color = 'var(--paper)';
      const paper = getComputedStyle(probe).color;
      probe.remove();
      const color = document.createElement('canvas').getContext('2d');
      color.fillStyle = style.backgroundColor;
      color.fillRect(0, 0, 1, 1);
      const borderSides = ['Top', 'Right', 'Bottom', 'Left'];
      const corners = ['TopLeft', 'TopRight', 'BottomRight', 'BottomLeft'];
      const captions = Array.from(active.canvas.querySelectorAll('.scene-captions .scene-caption'));
      const shownCaptions = () => captions.flatMap((caption, i) => {
        for (let el = caption; el !== active.canvas; el = el.parentElement) {
          const computed = getComputedStyle(el);
          if (computed.display === 'none' || computed.visibility !== 'visible' || Number(computed.opacity) === 0) return [];
        }
        return caption.getBoundingClientRect().height > 0 ? [i + 1] : [];
      });
      return { counts, hasCanvases: true, visible,
        hiddenDisplay: getComputedStyle(hidden.root).display,
        hiddenPlayback: playback(hidden.canvas), activePlayback: playback(active.canvas),
        background: style.backgroundColor, raised, paper, alpha: color.getImageData(0, 0, 1, 1).data[3],
        border: borderSides.every(side => parseFloat(style['border' + side + 'Width']) === 1),
        rounded: corners.every(corner => parseFloat(style['border' + corner + 'Radius']) > 0),
        description: svg?.getAttribute('aria-label')?.trim(),
        captions: captions.map(caption => caption.textContent.trim()), shownCaptions: shownCaptions(),
        captionSequence: ${reducedMotion} ? [] : (${inspectCaptionPlayback})(active.canvas.getAnimations({ subtree: true }), captions, shownCaptions),
        textChars: svg?.textContent.replace(/\\s+/g, ' ').trim().length,
        drawing: visible ? (${inspectSceneSvg})(svg, true) : null,
      };
    })()`)
    const label = `${context} ${scene}`
    assert.deepEqual(view.counts, [1, 1], `${label}: expected one wide and one narrow layout`)
    assert.equal(view.hasCanvases, true, `${label}: each layout needs a scene canvas`)
    assert.equal(view.visible, true, `${label}: ${activeLayout} layout must be visible`)
    assert.equal(view.hiddenDisplay, "none", `${label}: ${otherLayout} layout must use display: none`)
    assert.deepEqual(view.hiddenPlayback, { playing: false, running: 0 }, `${label}: hidden canvas must be stopped`)
    assert.equal(view.background, view.raised, `${label}: canvas background must use --paper-raised`)
    assert.notEqual(view.background, view.paper, `${label}: canvas and page backgrounds must differ`)
    assert.ok(view.alpha > 0 && view.border && view.rounded, `${label}: expected a visible card with 1px borders and rounded corners`)
    assert.ok(view.captions.every(Boolean), `${label}: scene captions must be nonempty`)
    assert.ok(view.textChars <= 180, `${label}: SVG text should stay concise (got ${view.textChars} chars)`)
    assert.ok(view.description, `${label}: drawing needs an accessible description`)
    assert.ok(view.drawing.textCount > 0 && view.drawing.textCount <= 14,
      `${label}: storyboard needs 1–14 text elements (got ${view.drawing.textCount})`)
    assert.deepEqual(view.drawing.issues, [], `${label}: SVG bounds or label collisions`)
    if (reducedMotion) {
      if (view.captions.length) {
        assert.deepEqual(view.shownCaptions, [view.captions.length], `${label}: reduced motion must display the final caption`)
      }
      assert.deepEqual(view.activePlayback, { playing: false, running: 0 }, `${label}: reduced motion must stop playback`)
    } else {
      assert.deepEqual(view.captionSequence, view.captions.map((_, i) => [i + 1]), `${label}: captions must appear one at a time in order`)
      assert.ok(view.activePlayback.playing && view.activePlayback.running > 0, `${label}: in-view scene should play`)
    }
  }
}

function checkRoute(route, context) {
  const state = evalPage(`({ path: location.pathname, missing: !!document.querySelector('.not-found') })`)
  const expected = new URL(`${baseUrl}${route}`).pathname
  assert.equal(state.path.replace(/\/$/, ""), expected.replace(/\/$/, ""), `${context}: unexpected route`)
  assert.equal(state.missing, false, `${context}: page must exist`)
  const images = checkImages(context)
  if (route.endsWith("/guides/console")) {
    const locale = route.startsWith("/en/") ? "en" : "zh"
    for (const theme of ["light", "dark", "mobile"]) {
      const path = new URL(`${baseUrl}/images/v2/overview/${locale}-${theme}.png`).pathname
      assert.ok(images.includes(path), `${context}: missing console screenshot ${path}`)
    }
  }
  checkNoHorizontalOverflow(context)
}

function run() {
  console.log(`Verifying docs site at ${baseUrl} (session: ${session})`)

  try {
    // 1. 每篇中英文文档都具有首屏页头动画，无正文重复场景。
    browser(["set", "viewport", "1440", "900"])
    const pages = [
      "getting-started/overview", "getting-started/install", "getting-started/quickstart",
      "guides/services", "guides/ports", "guides/private-access",
      "guides/wireguard", "guides/wireguard-clients", "guides/subnets", "guides/workers",
      "guides/console", "guides/operations", "configuration/overview", "configuration/master",
      "configuration/agent", "reference/cli", "reference/architecture", "getting-started/migration",
    ]
    const routes = ["/", "/en/", ...pages.flatMap((page) => [`/v2/${page}`, `/en/v2/${page}`])]
    const scenes = new Map()

    for (const route of routes) {
      const context = `desktop ${route}`
      clearErrors()
      openRoute(route, 450)
      checkRoute(route, context)
      if (route.includes("/v2/")) {
        const scene = checkDocHeader(context)
        const textCount = checkHeaderDrawing(context, scene)
        const path = route.replace(/^\/en\//, "/")
        const previous = scenes.get(scene)
        if (previous) assert.equal(previous.path, path, `${context}: Iso scene is reused on another page`)
        scenes.set(scene, { path, textFree: textCount === 0 && (previous?.textFree ?? true) })
      }
      const zoomableLinked = evalPage(`document.querySelectorAll('a img[data-zoomable]').length`)
      assert.equal(zoomableLinked, 0, `${context}: linked images must not be zoom-hijacked`)
      assertNoPageErrors(context)
    }
    assert.equal(scenes.size, 18, "expected 18 unique Iso scenes for the 36 articles")
    const legacyScenes = [...scenes].filter(([scene]) => !storyboardScenes.has(scene))
    assert.equal(legacyScenes.length, 8, "expected eight unchanged Iso scenes")
    const textFreeScenes = legacyScenes.filter(([, scene]) => scene.textFree).length
    assert.equal(textFreeScenes, legacyScenes.length, "expected all unchanged Iso scenes to be text-free in both locales")
    console.log(`PASS: ${routes.length} ZH/EN routes, 36 animated article headers (${textFreeScenes}/${legacyScenes.length} unchanged Iso scenes without text), healthy images`)

    browser(["set", "viewport", "1100", "900"])
    for (const route of ["/v2/configuration/master", "/en/v2/configuration/master"]) {
      const context = `1100px ${route}`
      clearErrors()
      openRoute(route)
      checkRoute(route, context)
      assertNoPageErrors(context)
    }
    browser(["set", "viewport", "1440", "900"])
    console.log("PASS: ZH/EN Master configuration pages have no horizontal overflow at 1100px")

    // 2. Locale switch & navigation
    openRoute("/", 400)
    browser(["click", '.locale-switch a[lang="en"]'])
    browser(["wait", "400"])
    const enState = evalPage(`({ path: location.pathname, lang: document.documentElement.lang })`)
    assert.ok(enState.path.endsWith("/en/"), `expected /en/ path, got ${enState.path}`)
    assert.equal(enState.lang, "en-US")

    openRoute("/en/v2/guides/services", 400)
    browser(["click", '.locale-switch a[lang="zh-CN"]'])
    browser(["wait", "400"])
    const zhState = evalPage(`({ path: location.pathname, lang: document.documentElement.lang })`)
    assert.ok(zhState.path.endsWith("/v2/guides/services"), `expected zh services path, got ${zhState.path}`)
    assert.equal(zhState.lang, "zh-CN")

    browser(["scrollintoview", ".doc-pager-link--next"])
    evalPage(`(() => { window.previousHeader = document.querySelector('.doc-article .scene-figure'); window.previousScene = window.previousHeader?.querySelector('svg')?.innerHTML; })()`)
    browser(["click", ".doc-pager-link--next"])
    browser(["wait", "600"])
    const nextPath = evalPage(`location.pathname`)
    assert.ok(nextPath.endsWith("/v2/guides/ports"), `expected next FRP tutorial, got ${nextPath}`)
    assert.equal(evalPage(`window.previousHeader?.isConnected === false`), true, "SPA navigation must remove the old header")
    assert.equal(evalPage(`window.previousScene !== document.querySelector('.doc-article .scene-figure svg')?.innerHTML`), true, "next tutorial must show its own scene")
    checkDocHeader("SPA navigation to port forwarding")
    assertNoPageErrors("locale & navigation")
    console.log("PASS: Locale switch (ZH <-> EN) and pager navigation")

    // 首页按用途进入教程；新文档搜索不混入旧版安装方式。
    for (const localeHome of ["/", "/en/"]) {
      openRoute(localeHome)
      const taskLinks = evalPage(`Array.from(document.querySelectorAll('.pillar-link')).map(a => new URL(a.href).pathname)`)
      assert.equal(taskLinks.length, 3, "home should offer three user tasks")
      for (const [index, page] of ["services", "wireguard", "workers"].entries()) {
        assert.ok(taskLinks[index].endsWith('/guides/' + page), `task ${index + 1} should lead to ${page}`)
      }
      browser(["click", ".search-trigger"])
      browser(["fill", ".search-input", "WireGuard"])
      browser(["wait", "500"])
      const searchLinks = evalPage(`Array.from(document.querySelectorAll('.search-result')).map(a => a.href)`)
      assert.ok(searchLinks.length > 0, "WireGuard search should find a tutorial")
      assert.ok(searchLinks.every(link => link.includes('/v2/')), "current search must not send new users to legacy docs")
      browser(["press", "Escape"])
      assertNoPageErrors("task navigation & search")
    }
    console.log("PASS: Three task entry points and current-document search in both languages")

    // 3. Light / Dark theme toggle
    openRoute("/", 400)
    // Click theme toggle until dark is active, then light, verify hero screenshots switch
    for (let i = 0; i < 3; i++) {
      const isDark = evalPage(`document.documentElement.classList.contains('dark')`)
      if (isDark) break
      browser(["click", ".theme-toggle"])
      browser(["wait", "200"])
    }
    assert.equal(evalPage(`document.documentElement.classList.contains('dark')`), true, "expected dark class active")
    const darkHero = evalPage(`({
      light: getComputedStyle(document.querySelector('.home-shot-img--light')).display,
      dark: getComputedStyle(document.querySelector('.home-shot-img--dark')).display,
    })`)
    assert.equal(darkHero.light, "none", "light hero image should be hidden in dark mode")
    assert.notEqual(darkHero.dark, "none", "dark hero image should be visible in dark mode")
    checkImages("home dark mode")

    for (let i = 0; i < 3; i++) {
      const isDark = evalPage(`document.documentElement.classList.contains('dark')`)
      if (!isDark) break
      browser(["click", ".theme-toggle"])
      browser(["wait", "200"])
    }
    assert.equal(evalPage(`document.documentElement.classList.contains('dark')`), false, "expected light mode active")
    const lightHero = evalPage(`({
      light: getComputedStyle(document.querySelector('.home-shot-img--light')).display,
      dark: getComputedStyle(document.querySelector('.home-shot-img--dark')).display,
    })`)
    assert.notEqual(lightHero.light, "none", "light hero image should be visible in light mode")
    assert.equal(lightHero.dark, "none", "dark hero image should be hidden in light mode")
    checkImages("home light mode")
    assertNoPageErrors("theme toggle")
    console.log("PASS: Light / Dark theme toggle and themed overview screenshots")

    // 4. Image zoom (Lightbox) on Home & DocPage + Tab/Shift+Tab focus trap + Escape focus restore
    openRoute("/", 400)
    browser(["focus", ".home-shot-trigger"])
    browser(["click", ".home-shot-trigger"])
    browser(["wait", "200"])
    const homeLb = evalPage(`(() => {
      const dialog = document.querySelector('dialog.lightbox-dialog');
      const img = dialog?.querySelector('.lightbox-img');
      return {
        open: Boolean(dialog && dialog.open),
        loaded: Boolean(img && img.complete && img.naturalWidth > 0),
        focusInDialog: Boolean(document.activeElement && dialog?.contains(document.activeElement)),
      };
    })()`)
    assert.equal(homeLb.open, true, "home lightbox dialog should open via showModal")
    assert.equal(homeLb.loaded, true, "home lightbox image should load")
    assert.equal(homeLb.focusInDialog, true, "focus should move inside lightbox on open")

    // Tab and Shift+Tab must remain trapped inside dialog.lightbox-dialog (never hit .skip-link)
    browser(["press", "Tab"])
    assert.equal(
      evalPage(`Boolean(document.activeElement?.closest('dialog.lightbox-dialog'))`),
      true,
      "Tab should stay inside lightbox dialog",
    )
    browser(["press", "Shift+Tab"])
    assert.equal(
      evalPage(`Boolean(document.activeElement?.closest('dialog.lightbox-dialog'))`),
      true,
      "Shift+Tab should stay inside lightbox dialog",
    )

    browser(["click", ".lightbox-actions button:first-child"])
    browser(["wait", "150"])
    assert.equal(evalPage(`Boolean(document.querySelector('.lightbox-img.is-actual'))`), true, "1:1 zoom should activate")
    browser(["press", "Escape"])
    browser(["wait", "150"])
    assert.equal(evalPage(`Boolean(document.querySelector('dialog.lightbox-dialog[open]'))`), false, "Escape should close home lightbox")
    assert.equal(
      evalPage(`document.activeElement?.classList.contains('home-shot-trigger')`),
      true,
      "Escape should restore focus to .home-shot-trigger",
    )

    openRoute("/v2/guides/services", 400)
    browser(["scrollintoview", ".prose img"])
    browser(["focus", ".prose img"])
    browser(["click", ".prose img"])
    browser(["wait", "200"])
    const docLb = evalPage(`({
      open: Boolean(document.querySelector('dialog.lightbox-dialog[open]')),
      title: document.querySelector('.lightbox-title')?.textContent || '',
      focusInDialog: Boolean(document.activeElement?.closest('dialog.lightbox-dialog')),
    })`)
    assert.equal(docLb.open, true, "doc lightbox should open")
    assert.ok(docLb.title.length > 0, "doc lightbox should show caption/alt")
    assert.equal(docLb.focusInDialog, true, "doc lightbox should capture focus")
    browser(["press", "Tab"])
    assert.equal(
      evalPage(`Boolean(document.activeElement?.closest('dialog.lightbox-dialog'))`),
      true,
      "Tab inside doc lightbox should stay trapped",
    )
    browser(["press", "Escape"])
    browser(["wait", "150"])
    assert.equal(evalPage(`Boolean(document.querySelector('dialog.lightbox-dialog[open]'))`), false, "Escape should close doc lightbox")
    assert.equal(
      evalPage(`document.activeElement?.tagName === 'IMG' && document.activeElement?.dataset?.zoomable === 'true'`),
      true,
      "Escape should restore focus to the triggering screenshot",
    )
    assertNoPageErrors("image lightbox")
    console.log("PASS: Image lightbox open, Tab/Shift+Tab focus trap, 1:1 zoom, and Escape focus restore")

    // 5. 首页动画在同一次挂载中切换宽窄布局，确保隐藏布局停播。
    for (const localeHome of ["/", "/en/"]) {
      openRoute(localeHome, 450)
      checkHomePillars(`desktop ${localeHome}`, "wide")
      browser(["set", "viewport", "390", "844"])
      checkHomePillars(`mobile ${localeHome}`, "narrow")
      browser(["set", "viewport", "1440", "900"])
      assertNoPageErrors(`pillar layout switch ${localeHome}`)
    }

    openRoute("/v2/guides/services", 450)
    evalPage(`document.querySelector('.scene-canvas')?.scrollIntoView({ block: 'center' })`)
    browser(["wait", "200"])

    const sceneLoopSnapshot0 = evalPage(`(() => {
      const figure = document.querySelector('.scene-figure');
      const canvas = figure?.querySelector('.scene-canvas');
      const svg = figure?.querySelector('svg.scene-drawing');
      const rect = svg?.getBoundingClientRect();
      const anims = svg ? svg.getAnimations({ subtree: true }) : [];
      const styles = anims.map((a) => {
        const target = a.effect?.target;
        const cs = target ? getComputedStyle(target) : null;
        return {
          playState: a.playState,
          isInfinite: a.effect?.getTiming?.().iterations === Infinity,
          startTime: typeof a.startTime === 'number' ? a.startTime : null,
          currentTime: typeof a.currentTime === 'number' ? a.currentTime : null,
          transform: cs?.transform || '',
          opacity: cs?.opacity || '',
        };
      });
      return {
        hasSvg: !!svg,
        isPlaying: !!canvas?.classList.contains('is-playing'),
        width: rect?.width || 0,
        height: rect?.height || 0,
        buttons: figure?.querySelectorAll('button').length || 0,
        anims: styles,
      };
    })()`)

    assert.equal(sceneLoopSnapshot0.hasSvg, true, "services scene should render svg")
    assert.ok(sceneLoopSnapshot0.width > 100 && sceneLoopSnapshot0.height > 100, "scene svg should have visible dimensions")
    assert.equal(sceneLoopSnapshot0.buttons, 0, "inline scene must not expose player buttons")
    assert.equal(sceneLoopSnapshot0.isPlaying, true, "visible scene should be playing")
    assert.ok(sceneLoopSnapshot0.anims.length > 0, "visible scene should have running WAAPI animations")
    for (const anim of sceneLoopSnapshot0.anims) {
      assert.equal(anim.playState, "running", "visible scene WAAPI animation should be running")
      assert.equal(anim.isInfinite, true, "scene loop animation should have Infinity iterations")
      assert.ok(Number.isFinite(anim.startTime) && Number.isFinite(anim.currentTime), "animation timing must be finite")
    }
    const startTimes = sceneLoopSnapshot0.anims.map((a) => a.startTime)
    assert.ok(
      Math.max(...startTimes) - Math.min(...startTimes) <= 50,
      `all scene tracks should start synchronized (spread ${Math.max(...startTimes) - Math.min(...startTimes)}ms)`,
    )

    // Wait and verify time advances + at least one tracked element actually changes transform or opacity
    browser(["wait", "500"])
    const sceneLoopSnapshot1 = evalPage(`(() => {
      const svg = document.querySelector('.scene-figure svg.scene-drawing');
      const anims = svg ? svg.getAnimations({ subtree: true }) : [];
      return anims.map((a) => {
        const target = a.effect?.target;
        const cs = target ? getComputedStyle(target) : null;
        return {
          currentTime: typeof a.currentTime === 'number' ? a.currentTime : null,
          transform: cs?.transform || '',
          opacity: cs?.opacity || '',
        };
      });
    })()`)
    assert.equal(sceneLoopSnapshot1.length, sceneLoopSnapshot0.anims.length, "track count should stay stable during loop")
    const advancedTime = sceneLoopSnapshot1.some((a, i) => a.currentTime > sceneLoopSnapshot0.anims[i].currentTime + 150)
    assert.equal(advancedTime, true, "loop animation currentTime should advance while visible")
    const changedVisual = sceneLoopSnapshot1.some(
      (a, i) => a.transform !== sceneLoopSnapshot0.anims[i].transform || a.opacity !== sceneLoopSnapshot0.anims[i].opacity,
    )
    assert.equal(changedVisual, true, "loop animation should visibly update transform or opacity")

    // Offscreen pause check on home page (scroll to bottom so top capability scene leaves viewport)
    openRoute("/", 450)
    evalPage(`window.scrollTo(0, document.body.scrollHeight)`)
    browser(["wait", "250"])
    const offscreenState = evalPage(`(() => {
      const firstCanvas = document.querySelector('.scene-canvas');
      const rect = firstCanvas?.getBoundingClientRect();
      const anims = firstCanvas ? firstCanvas.querySelector('svg')?.getAnimations({ subtree: true }) || [] : [];
      return {
        offscreen: !!rect && (rect.bottom < 0 || rect.top > window.innerHeight),
        isPlaying: !!firstCanvas?.classList.contains('is-playing'),
        runningCount: anims.filter((a) => a.playState === 'running').length,
      };
    })()`)
    assert.equal(offscreenState.offscreen, true, "first home scene should be scrolled offscreen")
    assert.equal(offscreenState.isPlaying, false, "offscreen scene should remove .is-playing")
    assert.equal(offscreenState.runningCount, 0, "offscreen scene should pause its WAAPI animations")

    // Hidden page pause check via visibilitychange
    evalPage(`document.querySelector('.scene-canvas')?.scrollIntoView({ block: 'center' })`)
    browser(["wait", "200"])
    assert.equal(evalPage(`document.querySelector('.scene-canvas')?.classList.contains('is-playing')`), true, "scrolled-in scene should resume playing")
    evalPage(`(() => {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
      document.dispatchEvent(new Event('visibilitychange'));
    })()`)
    browser(["wait", "150"])
    const hiddenState = evalPage(`(() => {
      const canvas = document.querySelector('.scene-canvas');
      const anims = canvas?.querySelector('svg')?.getAnimations({ subtree: true }) || [];
      return {
        isPlaying: !!canvas?.classList.contains('is-playing'),
        runningCount: anims.filter((a) => a.playState === 'running').length,
      };
    })()`)
    assert.equal(hiddenState.isPlaying, false, "hidden document should pause scene")
    assert.equal(hiddenState.runningCount, 0, "hidden document should have 0 running WAAPI animations")
    evalPage(`(() => {
      delete document.hidden;
      document.dispatchEvent(new Event('visibilitychange'));
    })()`)
    browser(["wait", "150"])

    // Emulate prefers-reduced-motion: reduce -> tracks cancelled, static SVG remains visible with 0 running animations
    browser(["set", "media", "light", "reduced-motion"])
    for (const localeHome of ["/", "/en/"]) {
      openRoute(localeHome, 400)
      checkHomePillars(`desktop reduced motion ${localeHome}`, "wide", true)
      assertNoPageErrors(`desktop reduced motion ${localeHome}`)
    }
    openRoute("/v2/guides/services", 400)
    const reducedState = evalPage(`(() => {
      const canvas = document.querySelector('.scene-canvas');
      const svg = canvas?.querySelector('svg.scene-drawing');
      const rect = svg?.getBoundingClientRect();
      const anims = svg ? svg.getAnimations({ subtree: true }) : [];
      const shapes = Array.from(svg?.querySelectorAll('path, circle, rect, line, ellipse, polygon, polyline') || []);
      const visibleShapes = shapes.filter((el) => parseFloat(getComputedStyle(el).opacity || '1') > 0).length;
      return {
        playing: !!canvas?.classList.contains('is-playing'),
        runningAnims: anims.filter((a) => a.playState === 'running').length,
        totalAnims: anims.length,
        width: rect?.width || 0,
        height: rect?.height || 0,
        visibleShapes,
      };
    })()`)
    assert.equal(reducedState.playing, false, "reduced-motion should not play")
    assert.equal(reducedState.runningAnims, 0, "reduced-motion should have 0 running WAAPI animations")
    assert.equal(reducedState.totalAnims, 0, "reduced-motion should cancel active tracks")
    assert.ok(reducedState.width > 100 && reducedState.height > 100 && reducedState.visibleShapes > 0, "reduced-motion should still show meaningful static SVG")
    browser(["set", "media", "light"])
    assertNoPageErrors("scene loops and reduced-motion")
    console.log("PASS: Three task-focused looping scenes, synced tracks, offscreen/hidden pause, reduced-motion, and 0 errors")

    // 6. 移动深色模式下检查页头动画，开启减少动态后复核静态插图。
    browser(["set", "viewport", "390", "844"])
    for (let i = 0; i < 3 && !evalPage(`document.documentElement.classList.contains('dark')`); i++) {
      browser(["click", ".theme-toggle"])
    }
    for (const route of routes) {
      const context = `mobile dark ${route}`
      const reducedContext = `mobile dark reduced motion ${route}`
      clearErrors()
      browser(["set", "media", "dark"])
      openRoute(route, 400)
      checkRoute(route, context)
      if (route.includes("/v2/")) {
        const scene = checkDocHeader(context)
        const expected = scenes.get(scene)
        assert.equal(expected?.path, route.replace(/^\/en\//, "/"), `${context}: unexpected Iso scene`)
        const textCount = checkHeaderDrawing(context, scene)
        if (expected.textFree) assert.equal(textCount, 0, `${context}: expected a text-free Iso scene`)
        browser(["set", "media", "dark", "reduced-motion"])
        browser(["wait", "150"])
        assert.equal(checkDocHeader(reducedContext, true), scene, `${reducedContext}: expected the same Iso scene`)
        assert.equal(checkHeaderDrawing(reducedContext, scene), textCount, `${reducedContext}: expected the same text elements`)
      } else {
        browser(["set", "media", "dark", "reduced-motion"])
        checkHomePillars(reducedContext, "narrow", true)
      }
      assert.equal(evalPage(`document.documentElement.classList.contains('dark')`), true, "mobile sweep must use dark theme")
      assertNoPageErrors(context)
    }
    openRoute("/v2/guides/console", 350)
    browser(["click", ".menu-button"])
    browser(["wait", "250"])
    assert.equal(evalPage(`document.getElementById('site-sidebar')?.classList.contains('is-open')`), true, "mobile drawer should open")
    browser(["click", ".sidebar-close"])
    browser(["wait", "250"])
    assert.equal(evalPage(`document.getElementById('site-sidebar')?.classList.contains('is-open')`), false, "mobile drawer should close")
    assertNoPageErrors("mobile sweep")
    console.log(`PASS: ${routes.length} mobile dark routes, animated and static headers, visible titles, zero overflow and drawer navigation`)
  } finally {
    try {
      browser(["close"])
    } catch {
      // ignore close errors if session was never created
    }
  }
}

run()
