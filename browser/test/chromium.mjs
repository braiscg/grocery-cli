// Pruebas en Chromium real, sin red: todas las peticiones a
// supermercado.eroski.es se responden con fixtures sintéticas locales y
// cualquier otra se aborta. El resolvedor de nombres está anulado, así que
// nada sale de la máquina aunque una ruta fallara.
//
// Uso (playwright-core fuera del repo, Chromium ya instalado):
//   PLAYWRIGHT_CORE=/ruta/node_modules/playwright-core \
//   CHROMIUM=/ruta/chrome node browser/test/chromium.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const aqui = dirname(fileURLToPath(import.meta.url));
const extension = realpathSync(join(aqui, "..", "eroski-cart"));
const fixture = (f) => readFileSync(join(aqui, "testdata", f), "utf8");
const lector = readFileSync(join(extension, "cesta-url.js"), "utf8") + "\n" + readFileSync(join(extension, "reader.js"), "utf8");

const pw = await import(pathToFileURL(join(process.env.PLAYWRIGHT_CORE, "index.mjs")).href);
const CHROMIUM = process.env.CHROMIUM;
const ARGS = ["--host-resolver-rules=MAP * ~NOTFOUND", "--disable-background-networking", "--disable-component-update", "--no-first-run"];

const CESTA = "https://supermercado.eroski.es/es/mycart/?basketType=ALI";
const ORIGEN = "https://supermercado.eroski.es";

let fallos = 0;
async function prueba(nombre, fn) {
  try {
    await fn();
    console.log(`ok   ${nombre}`);
  } catch (e) {
    fallos++;
    console.log(`FALLA ${nombre}\n     ${String(e.message).split("\n").join("\n     ")}`);
  }
}

// Sirve `paginas` (ruta+consulta -> HTML), deja pasar los ficheros de la
// extensión y aborta todo lo demás. Devuelve
// la lista de peticiones que no eran a Eroski, que debe quedar vacía.
async function servir(context, paginas) {
  const ajenas = [];
  await context.route("**/*", (route) => {
    const u = new URL(route.request().url());
    // Los ficheros de la propia extensión son locales.
    if (u.protocol === "chrome-extension:") {
      return route.continue();
    }
    if (u.origin === ORIGEN && Object.hasOwn(paginas, u.pathname + u.search)) {
      return route.fulfill({ status: 200, contentType: "text/html; charset=utf-8", body: paginas[u.pathname + u.search] });
    }
    if (u.origin !== ORIGEN) {
      ajenas.push(u.origin);
    }
    return route.abort();
  });
  return ajenas;
}

// --- 1. El lector sobre fixtures, en una página normal ----------------------

const dos = fixture("cart_two_lines.html");
const vacia = fixture("cart_empty.html");
const logout = "https://areacliente.eroski.es/areacliente/es/logout?service=ficticio";
const enlace = `<a class="checkinout-button online-orders" href="${logout}">Cerrar sesión</a>`;
const cambia = (base, de, a) => {
  const r = base.replace(de, a);
  assert.notEqual(r, base, `la variante no cambia la página: ${de}`);
  return r;
};

const cambiaTodos = (base, de, a) => {
  const r = base.replaceAll(de, a);
  assert.notEqual(r, base, `la variante no cambia la página: ${de}`);
  return r;
};

// Abre una fila de cesta; SEGUNDA es la apertura de la segunda fila.
const SEGUNDA = '<div class="row shopping-cart-item">\n    <div class="shopping-cart-item-content">\n      <div class="col col-xs-2 product-image product-image-900002';
const ocultarFila = (base, n, atributo) => {
  const marca = '<div class="row shopping-cart-item">';
  const partes = base.split(marca);
  assert.equal(partes.length, 3, "la fixture debería tener dos filas");
  return partes[0] + (n === 1 ? `<div ${atributo} class="row shopping-cart-item">` : marca) + partes[1] + (n === 2 ? `<div ${atributo} class="row shopping-cart-item">` : marca) + partes[2];
};

const LINEAS = [
  { id: "9000001", nombre: "Garbanzo cocido ficticio 400 g", cantidad: "1", importe: "1,35", porUnidad: true },
  { id: "900002", nombre: "Pan de molde ficticio 450 g", cantidad: "3", importe: "2,75", porUnidad: false },
];

const casos = [
  ["cesta con dos líneas", CESTA, () => dos, { estado: "cesta", lineas: LINEAS, total: "4,10" }],
  ["cesta sin parámetros", "https://supermercado.eroski.es/es/mycart/", () => dos, { estado: "cesta", lineas: LINEAS, total: "4,10" }],
  ["cesta vacía", CESTA, () => vacia, { estado: "vacia" }],
  ["sin bloque de sesión", CESTA, () => cambia(vacia, 'class="login-check"', 'class="user-bar"'), { estado: "sin-sesion" }],
  ["cierre de sesión en otro host", CESTA, () => cambia(vacia, logout, "https://areacliente.example.com/areacliente/es/logout"), { estado: "sin-sesion" }],
  ["cierre de sesión por http", CESTA, () => cambia(vacia, logout, "http://areacliente.eroski.es/areacliente/es/logout"), { estado: "sin-sesion" }],
  ["cierre de sesión solo en un comentario", CESTA, () => cambia(vacia, enlace, `<!-- ${enlace} -->`), { estado: "sin-sesion" }],
  ["cierre de sesión dentro de <template>", CESTA, () => cambia(vacia, enlace, `<template>${enlace}</template>`), { estado: "sin-sesion" }],
  ["cierre de sesión oculto", CESTA, () => cambia(vacia, '<a class="checkinout-button', '<a hidden class="checkinout-button'), { estado: "sin-sesion" }],
  ["antecesor inerte", CESTA, () => cambia(vacia, '<div class="checkout">', '<div class="checkout" inert>'), { estado: "sin-sesion" }],
  ["antecesor con display none", CESTA, () => cambia(vacia, '<div class="checkout">', '<div class="checkout" style="DISPLAY: none">'), { estado: "sin-sesion" }],
  ["bloque fuera del <header>", CESTA, () => cambia(cambia(vacia, "<header>", "<div>"), "</header>", "</div>"), { estado: "sin-sesion" }],
  ["dos bloques de sesión", CESTA, () => cambia(vacia, "</header>", '<div class="login-check"></div></header>'), { estado: "marcado" }],
  ["dos enlaces de cierre", CESTA, () => cambia(vacia, enlace, enlace + enlace), { estado: "marcado" }],
  ["captcha en la dirección de la cesta", CESTA, () => fixture("captcha.html"), { estado: "bloqueo" }],
  ["otra ruta", "https://supermercado.eroski.es/es/myorders/", () => dos, { estado: "fuera" }],
  ["otro basketType", "https://supermercado.eroski.es/es/mycart/?basketType=OTRO", () => dos, { estado: "fuera" }],
  ["vista parcial: contador mayor que las líneas", CESTA, () => fixture("cart_partial.html"), { estado: "parcial", lineas: LINEAS }],
  ["contador una línea por encima", CESTA, () => cambia(dos, '<span class="shopping-carts-lines">2</span>', '<span class="shopping-carts-lines">3</span>'), { estado: "parcial", lineas: LINEAS }],
  ["contador menor que las líneas", CESTA, () => cambia(dos, '<span class="shopping-carts-lines">2</span>', '<span class="shopping-carts-lines">1</span>'), { estado: "marcado" }],
  ["contador positivo sin líneas", CESTA, () => cambia(vacia, '<span class="shopping-carts-lines">0</span>', '<span class="shopping-carts-lines">2</span>'), { estado: "marcado" }],
  // Filas ocultas: no cuentan ni se leen.
  ["segunda fila con hidden", CESTA, () => ocultarFila(dos, 2, "hidden"), { estado: "parcial", lineas: [LINEAS[0]] }],
  ["primera fila con aria-hidden", CESTA, () => ocultarFila(dos, 1, 'aria-hidden="true"'), { estado: "parcial", lineas: [LINEAS[1]] }],
  ["segunda fila con clase d-none", CESTA, () => cambia(dos, SEGUNDA, SEGUNDA.replace("shopping-cart-item", "shopping-cart-item d-none")), { estado: "parcial", lineas: [LINEAS[0]] }],
  ["segunda fila dentro de un antecesor display none", CESTA, () => cambia(cambia(dos, SEGUNDA, `<div style="display:none">${SEGUNDA}`), "  </div>\n</div>\n</div></div></div>", "  </div>\n</div>\n</div>\n</div></div></div>"), { estado: "parcial", lineas: [LINEAS[0]] }],
  ["segunda fila oculta solo por CSS", CESTA, () => cambia(cambia(dos, "</head>", "<style>.x-oculta{display:none}</style></head>"), SEGUNDA, SEGUNDA.replace("shopping-cart-item", "shopping-cart-item x-oculta")), { estado: "parcial", lineas: [LINEAS[0]] }],
  ["segunda fila con visibility hidden por CSS", CESTA, () => cambia(cambia(dos, "</head>", "<style>.x-invisible{visibility:hidden}</style></head>"), SEGUNDA, SEGUNDA.replace("shopping-cart-item", "shopping-cart-item x-invisible")), { estado: "parcial", lineas: [LINEAS[0]] }],
  ["ambas filas ocultas", CESTA, () => cambiaTodos(dos, '<div class="row shopping-cart-item">', '<div hidden class="row shopping-cart-item">'), { estado: "marcado" }],
  ["contenedor de líneas inerte", CESTA, () => cambia(dos, '<div class="shopping-cart-content">', '<div class="shopping-cart-content" inert>'), { estado: "marcado" }],
  ["fila fuera de la ventana pero visible", CESTA, () => cambia(dos, SEGUNDA, `<div style="height:5000px"></div>${SEGUNDA}`), { estado: "cesta", lineas: LINEAS, total: "4,10" }],
  ["vista parcial con una línea mal formada", CESTA, () => cambia(fixture("cart_partial.html"), 'data-productid="900002"', 'data-productid="900003"'), { estado: "marcado" }],
  ["contador ilegible", CESTA, () => cambia(dos, '<span class="shopping-carts-lines">2</span>', '<span class="shopping-carts-lines">dos</span>'), { estado: "marcado" }],
  ["totales distintos", CESTA, () => cambia(dos, '<span class="shopping-cart-inactive"><span class="price"><span>4,10', '<span class="shopping-cart-inactive"><span class="price"><span>4,20'), { estado: "marcado" }],
  ["total sin la forma estricta", CESTA, () => cambia(dos, '<span class="shopping-cart-mobile"><span class="price"><span>4,10', '<span class="shopping-cart-mobile"><span class="price"><span>4.10'), { estado: "marcado" }],
  ["cesta vacía con total", CESTA, () => cambia(vacia, "<span>0,00</span>", "<span>1,00</span>"), { estado: "marcado" }],
  ["vacía sin contenedor de líneas", CESTA, () => cambia(vacia, '<div class="shopping-cart-content"></div>', ""), { estado: "marcado" }],
  ["cantidad que no coincide con el enlace", CESTA, () => cambia(dos, 'data-current-quantity="3"', 'data-current-quantity="2"'), { estado: "marcado" }],
  ["cantidad cero", CESTA, () => cambia(cambia(dos, 'value="3"', 'value="0"'), 'data-current-quantity="3"', 'data-current-quantity="0"'), { estado: "marcado" }],
  ["importe de línea ilegible", CESTA, () => cambia(dos, "<span>2,75</span>", "<span>2,7</span>"), { estado: "marcado" }],
  ["IDs que no coinciden", CESTA, () => cambia(dos, 'data-productid="900002"', 'data-productid="900003"'), { estado: "marcado" }],
  ["producto repetido", CESTA, () => dos.replaceAll("900002", "9000001"), { estado: "marcado" }],
  ["línea sin nombre", CESTA, () => cambia(dos, "<p>Garbanzo cocido ficticio 400 g</p>", "<p> </p>"), { estado: "marcado" }],
  // Regresiones de la revisión de 0d6a346.
  ["cierre de sesión con puerto 8443", CESTA, () => cambia(vacia, logout, "https://areacliente.eroski.es:8443/areacliente/es/logout?service=ficticio"), { estado: "sin-sesion" }],
  ["cierre de sesión con credenciales en la URL", CESTA, () => cambia(vacia, logout, "https://u:p@areacliente.eroski.es/areacliente/es/logout"), { estado: "sin-sesion" }],
  ["dos cifras en la caja del total", CESTA, () => cambia(dos, '<span class="shopping-cart-mobile"><span class="price"><span>4,10</span>', '<span class="shopping-cart-mobile"><span class="price"><span>4,10</span><span>9,99</span>'), { estado: "marcado" }],
  ["total en otra divisa", CESTA, () => cambiaTodos(dos, '<span>4,10</span><span class="euro">€</span>', '<span>4,10</span><span class="euro">$</span>'), { estado: "marcado" }],
  ["total sin símbolo del euro", CESTA, () => cambiaTodos(dos, '<span>4,10</span><span class="euro">€</span>', "<span>4,10</span>"), { estado: "marcado" }],
  ["texto suelto en la caja del total", CESTA, () => cambiaTodos(dos, '<span>4,10</span><span class="euro">€</span>', '<span>4,10</span><span class="euro">€</span> + 2,00 USD'), { estado: "marcado" }],
  ["segunda cifra en el importe de una línea", CESTA, () => cambia(dos, '<span>1,35</span><span class="euro">€</span>', '<span>1,35</span><span class="euro">€</span><span>0,90</span>'), { estado: "marcado" }],
  ["importe de línea en otra divisa", CESTA, () => cambia(dos, '<span>1,35</span><span class="euro">€</span>', '<span>1,35</span><span class="euro">GBP</span>'), { estado: "marcado" }],
  ["párrafo añadido antes del nombre", CESTA, () => cambia(dos, "<p>Garbanzo cocido ficticio 400 g</p>", "<p>Oferta 2x1</p><p>Garbanzo cocido ficticio 400 g</p>"), { estado: "marcado" }],
  ["párrafos anidados de detalle junto al nombre", CESTA, () => cambia(dos, '<div class="offer_alerts"></div>', '<div class="offer_alerts"><p>Oferta</p><p>Otro detalle</p></div>'), { estado: "cesta", lineas: LINEAS, total: "4,10" }],
  ["segundo párrafo directo después del nombre", CESTA, () => cambia(dos, "<p>Garbanzo cocido ficticio 400 g</p>", "<p>Garbanzo cocido ficticio 400 g</p><p>Detalle</p>"), { estado: "marcado" }],
  ["nombre con marcado dentro", CESTA, () => cambia(dos, "<p>Garbanzo cocido ficticio 400 g</p>", "<p><b>Oferta</b> Garbanzo cocido ficticio 400 g</p>"), { estado: "marcado" }],
];

const navegador = await pw.chromium.launch({ executablePath: CHROMIUM, args: ARGS });
try {
  for (const [nombre, url, pagina, esperado] of casos) {
    await prueba(`lector: ${nombre}`, async () => {
      const context = await navegador.newContext();
      try {
        const u = new URL(url);
        const html = pagina();
        const ajenas = await servir(context, { [u.pathname + u.search]: html });
        const page = await context.newPage();
        await page.goto(url);
        const antes = await page.evaluate(() => document.documentElement.outerHTML);
        const r = await page.evaluate(lector);
        assert.equal(r.estado, esperado.estado, JSON.stringify(r));
        if (esperado.estado === "marcado") {
          assert.equal(typeof r.motivo, "string");
          assert.doesNotMatch(r.motivo, /ficticio|900|https?:/, "el motivo cita la página");
        } else {
          assert.deepEqual(r, esperado);
        }
        assert.equal(await page.evaluate(() => document.documentElement.outerHTML), antes, "el lector cambió el DOM");
        assert.deepEqual(ajenas, []);
      } finally {
        await context.close();
      }
    });
  }

  await prueba("lector: cantidad editada en la página y sin guardar", async () => {
    const context = await navegador.newContext();
    try {
      await servir(context, { "/es/mycart/?basketType=ALI": dos });
      const page = await context.newPage();
      await page.goto(CESTA);
      await page.locator("#item-basket-900002 input.quantity").fill("5");
      const r = await page.evaluate(lector);
      assert.equal(r.estado, "marcado");
      assert.match(r.motivo, /editando/);
    } finally {
      await context.close();
    }
  });

  await prueba("lector: no lee dentro de un iframe aunque el iframe sea la cesta", async () => {
    const context = await navegador.newContext();
    try {
      await servir(context, {
        "/es/mycart/": '<!DOCTYPE html><iframe src="/es/mycart/?basketType=ALI"></iframe>',
        "/es/mycart/?basketType=ALI": dos,
      });
      const page = await context.newPage();
      await page.goto("https://supermercado.eroski.es/es/mycart/");
      const marco = page.frames().find((f) => f !== page.mainFrame());
      await marco.waitForLoadState();
      assert.equal(marco.url(), CESTA);
      assert.deepEqual(await marco.evaluate(lector), { estado: "fuera" });
    } finally {
      await context.close();
    }
  });
} finally {
  await navegador.close();
}

// --- 2. La extensión cargada en Chromium ------------------------------------

// ID de una extensión descomprimida: SHA-256 de la ruta, 32 primeras cifras
// hexadecimales pasadas a a-p.
const idDe = (ruta) =>
  [...createHash("sha256").update(ruta).digest("hex").slice(0, 32)].map((c) => String.fromCharCode(97 + parseInt(c, 16))).join("");

const PAGINAS = { "/es/mycart/?basketType=ALI": dos, "/es/mycart/": fixture("cart_partial.html"), "/es/myorders/": dos };

async function conExtension(ruta, fn, paginas = PAGINAS) {
  const perfil = mkdtempSync(join(tmpdir(), "eroski-cart-perfil-"));
  const context = await pw.chromium.launchPersistentContext(perfil, {
    executablePath: CHROMIUM,
    headless: true,
    args: [...ARGS, `--disable-extensions-except=${ruta}`, `--load-extension=${ruta}`],
  });
  const errores = [];
  context.on("weberror", (e) => errores.push(String(e.error())));
  try {
    const ajenas = await servir(context, paginas);
    await fn(context, idDe(ruta));
    assert.deepEqual(ajenas, [], "peticiones fuera de las fixtures");
    assert.deepEqual(errores, [], "errores de JavaScript");
  } finally {
    await context.close();
    rmSync(perfil, { recursive: true, force: true });
  }
}

const textoPopup = (page) => page.locator("#salida").innerText();

await prueba("extensión: carga MV3 y el popup se pinta sin errores", async () => {
  await conExtension(extension, async (context, id) => {
    const page = await context.newPage();
    const consola = [];
    page.on("console", (m) => m.type() === "error" && consola.push(m.text()));
    await page.goto(`chrome-extension://${id}/popup.html`);
    // Abierto como pestaña, la pestaña activa es el propio popup: no es la
    // cesta y no se inyecta nada.
    await page.getByText("Esta pestaña no es tu cesta de Eroski.").waitFor();
    const m = await page.evaluate(() => chrome.runtime.getManifest());
    assert.deepEqual(m.permissions, ["activeTab", "scripting"]);
    assert.equal(m.host_permissions, undefined);
    assert.deepEqual(consola, []);
  });
});

await prueba("extensión: sin el clic no ve la dirección de la cesta ni puede inyectar", async () => {
  await conExtension(extension, async (context, id) => {
    const cesta = await context.newPage();
    await cesta.goto(CESTA);
    const page = await context.newPage();
    await page.goto(`chrome-extension://${id}/popup.html`);
    const r = await page.evaluate(async () => {
      const yo = await chrome.tabs.getCurrent();
      const tabs = await chrome.tabs.query({});
      const t = tabs.find((x) => x.id !== yo.id);
      let error = null;
      try {
        await chrome.scripting.executeScript({ target: { tabId: t.id }, files: ["reader.js"] });
      } catch (e) {
        error = String(e.message);
      }
      return { urls: tabs.map((x) => x.url || null), error };
    });
    assert.ok(r.urls.every((u) => u === null || u.startsWith("chrome-extension://")), JSON.stringify(r.urls));
    assert.ok(r.error, "la inyección sin clic debería fallar");
  });
});

// La concesión de activeTab solo llega con el clic real en el icono, que no
// se puede automatizar. Para ejercitar el popup de principio a fin se usa
// una copia temporal, solo de prueba, con permiso de host sobre la tienda en
// lugar del clic. Esa copia no se entrega.
await prueba("extensión (copia de prueba con permiso de host): el popup lee la cesta y lo pinta como texto", async () => {
  const copia = realpathSync(mkdtempSync(join(tmpdir(), "eroski-cart-copia-")));
  try {
    cpSync(extension, copia, { recursive: true });
    const m = JSON.parse(readFileSync(join(copia, "manifest.json"), "utf8"));
    m.host_permissions = ["https://supermercado.eroski.es/*"];
    writeFileSync(join(copia, "manifest.json"), JSON.stringify(m));
    await conExtension(copia, async (context, id) => {
      const leerCon = async (url) => {
        const cesta = await context.newPage();
        await cesta.goto(url);
        const popup = await context.newPage();
        await popup.goto(`chrome-extension://${id}/popup.html`);
        // El popup lee la pestaña activa de su ventana. Abierto como
        // pestaña, se activa la de la cesta y se pulsa «Volver a leer».
        await popup.evaluate(async (tabUrl) => {
          const [t] = await chrome.tabs.query({ url: tabUrl });
          await chrome.tabs.update(t.id, { active: true });
        }, url);
        await popup.locator("#releer").click();
        await popup.waitForFunction(() => !document.querySelector("#salida").innerText.includes("Leyendo"));
        const texto = await textoPopup(popup);
        const html = await popup.locator("#salida").evaluate((e) => e.innerHTML);
        await cesta.close();
        await popup.close();
        return { texto, html };
      };
      const r = await leerCon(CESTA);
      assert.match(r.texto, /2 líneas en la cesta\./);
      assert.match(r.texto, /Garbanzo cocido ficticio 400 g/);
      assert.match(r.texto, /1,35 €\s+precio por unidad/);
      assert.match(r.texto, /2,75 €\s+importe mostrado; no se sabe si es por unidad o por línea/);
      assert.match(r.texto, /Total que muestra Eroski: 4,10 €/);
      assert.doesNotMatch(r.html, /<script/, "el popup copió marcado de la página");
      // El único enlace es «Guardar lectura», con su dirección blob: propia.
      const enlaces = [...r.html.matchAll(/<a\b[^>]*>/g)].map((m) => m[0]);
      assert.equal(enlaces.length, 1, enlaces.join(" "));
      assert.match(enlaces[0], /^<a class="boton" id="guardar" href="blob:chrome-extension:\/\/[a-p]{32}\/[0-9a-f-]{36}" download="lectura-cesta-eroski\.json">$/);

      const parcial = await leerCon("https://supermercado.eroski.es/es/mycart/");
      assert.match(parcial.texto, /Vista parcial: 2 líneas comprobadas\. La cesta podría tener más líneas/);
      assert.match(parcial.texto, /Total no mostrado/);
      assert.doesNotMatch(parcial.texto, /12,40|Total que muestra/);

      const fuera = await leerCon("https://supermercado.eroski.es/es/myorders/");
      assert.match(fuera.texto, /Esta pestaña no es tu cesta de Eroski\./);
    });
  } finally {
    rmSync(copia, { recursive: true, force: true });
  }
});

// --- 3. «Guardar lectura» y la CLI -------------------------------------------
//
// Con la misma copia de prueba (permiso de host en lugar del clic), se pulsa
// «Guardar lectura», se recoge el archivo que descarga Chromium y se compara
// byte a byte con las fixtures que usan las pruebas en Go. Después se le pasa
// a la CLI real, compilada aquí, sin red.

const raiz = realpathSync(join(aqui, "..", ".."));
const fixtureGo = (f) => readFileSync(join(raiz, "cmd", "grocery", "testdata", f), "utf8");
const sinSesion = cambia(vacia, 'class="login-check"', 'class="user-bar"');
const marcadoAmbiguo = cambia(dos, 'data-current-quantity="3"', 'data-current-quantity="2"');

async function conCopiaConHost(paginas, fn) {
  const copia = realpathSync(mkdtempSync(join(tmpdir(), "eroski-cart-copia-")));
  try {
    cpSync(extension, copia, { recursive: true });
    const m = JSON.parse(readFileSync(join(copia, "manifest.json"), "utf8"));
    m.host_permissions = ["https://supermercado.eroski.es/*"];
    writeFileSync(join(copia, "manifest.json"), JSON.stringify(m));
    await conExtension(copia, fn, paginas);
  } finally {
    rmSync(copia, { recursive: true, force: true });
  }
}

// Abre el popup sobre `url` y devuelve el popup ya pintado, con la pestaña
// de la cesta todavía abierta.
async function abrirPopup(context, id, url) {
  const cesta = await context.newPage();
  await cesta.goto(url);
  const popup = await context.newPage();
  await popup.goto(`chrome-extension://${id}/popup.html`);
  await popup.evaluate(async (tabUrl) => {
    const [t] = await chrome.tabs.query({ url: tabUrl });
    await chrome.tabs.update(t.id, { active: true });
  }, url);
  await popup.locator("#releer").click();
  await popup.waitForFunction(() => !document.querySelector("#salida").innerText.includes("Leyendo"));
  return { cesta, popup };
}

async function guardar(popup) {
  const [descarga] = await Promise.all([popup.waitForEvent("download"), popup.locator("#guardar").click()]);
  assert.equal(descarga.suggestedFilename(), "lectura-cesta-eroski.json");
  assert.match(descarga.url(), /^blob:chrome-extension:\/\//);
  return readFileSync(await descarga.path(), "utf8");
}

const exportadas = {};

await prueba("guardar lectura: cesta con líneas y cesta vacía, idénticas a las fixtures de la CLI", async () => {
  for (const [nombre, html, fixtureCli] of [
    ["dos-lineas", dos, "lectura-cesta-dos-lineas.json"],
    ["vacia", vacia, "lectura-cesta-vacia.json"],
  ]) {
    await conCopiaConHost({ "/es/mycart/?basketType=ALI": html }, async (context, id) => {
      const { cesta, popup } = await abrirPopup(context, id, CESTA);
      const texto = await textoPopup(popup);
      assert.match(texto, /Lectura capturada al abrir el panel \(o al pulsar «Volver a leer»\) a las [0-9]{2}:[0-9]{2}:[0-9]{2}\./);
      assert.match(texto, /No se actualiza sola/);
      assert.equal(await popup.locator("#guardar").getAttribute("download"), "lectura-cesta-eroski.json");
      const archivo = await guardar(popup);
      assert.equal(archivo, fixtureGo(fixtureCli), `${nombre}: el archivo no es la fixture`);
      assert.doesNotMatch(archivo, /ficticio|https?:|eroski\.es|nombre/);
      exportadas[nombre] = archivo;

      // «Volver a leer» suelta la dirección anterior: ya no se puede bajar.
      const anterior = await popup.locator("#guardar").getAttribute("href");
      await popup.locator("#releer").click();
      await popup.locator("#guardar").waitFor();
      assert.notEqual(await popup.locator("#guardar").getAttribute("href"), anterior);
      const viva = await popup.evaluate(async (u) => {
        try {
          await (await fetch(u)).text();
          return true;
        } catch (_) {
          return false;
        }
      }, anterior);
      assert.equal(viva, false, "la lectura anterior sigue disponible");
      await cesta.close();
      await popup.close();
    });
  }
});

await prueba("guardar lectura: no existe para parcial, sin sesión, marcado, bloqueo ni otra página", async () => {
  await conCopiaConHost(
    {
      "/es/mycart/?basketType=ALI": fixture("cart_partial.html"),
      "/es/mycart/": sinSesion,
      "/es/myorders/": dos,
    },
    async (context, id) => {
      for (const url of [CESTA, "https://supermercado.eroski.es/es/mycart/", "https://supermercado.eroski.es/es/myorders/"]) {
        const { cesta, popup } = await abrirPopup(context, id, url);
        assert.equal(await popup.locator("#guardar").count(), 0, url);
        assert.equal(await popup.locator("a").count(), 0, url);
        await cesta.close();
        await popup.close();
      }
    },
  );
  await conCopiaConHost({ "/es/mycart/?basketType=ALI": marcadoAmbiguo, "/es/mycart/": fixture("captcha.html") }, async (context, id) => {
    for (const url of [CESTA, "https://supermercado.eroski.es/es/mycart/"]) {
      const { cesta, popup } = await abrirPopup(context, id, url);
      assert.equal(await popup.locator("#guardar").count(), 0, url);
      await cesta.close();
      await popup.close();
    }
  });
});

// La CLI se compila en un directorio temporal y lee el archivo descargado.
// No construye el adaptador de la tienda: no hace falta red ni sesión.
await prueba("guardar lectura → grocery plan --cart: la CLI acepta lo exportado", async () => {
  assert.ok(exportadas["dos-lineas"] && exportadas.vacia, "faltan las lecturas exportadas");
  const tmp = mkdtempSync(join(tmpdir(), "eroski-cart-cli-"));
  try {
    const bin = join(tmp, "grocery");
    const build = spawnSync("go", ["build", "-o", bin, "./cmd/grocery"], { cwd: raiz, encoding: "utf8" });
    assert.equal(build.status, 0, build.stderr);
    const lista = join(tmp, "lista.txt");
    writeFileSync(lista, "9000001 3\n900002 2\n0900777 0.5\n");
    const env = { ...process.env, GROCERY_STORE: "", HTTPS_PROXY: "http://127.0.0.1:9", HTTP_PROXY: "http://127.0.0.1:9" };
    const plan = (archivo, ...extra) => {
      const f = join(tmp, "lectura.json");
      writeFileSync(f, archivo);
      const r = spawnSync(bin, ["--store", "eroski", "plan", "--cart", f, "--json", ...extra], { encoding: "utf8", env });
      return { status: r.status, out: r.stdout ? JSON.parse(r.stdout) : null, err: r.stderr };
    };

    const llena = plan(exportadas["dos-lineas"], "--budget", "20,00", "-f", lista);
    assert.equal(llena.status, 1, llena.err);
    assert.equal(llena.out.observedCartTotal, "4.10");
    assert.deepEqual(
      llena.out.lines.map((l) => [l.id, l.current, l.target, l.toAdd, l.status]),
      [
        ["9000001", 1, 3, 2, "add"],
        ["900002", 3, 2, 0, "above_target"],
        ["0900777", 0, 0.5, 0.5, "add"],
      ],
    );
    assert.equal(llena.out.forecastTotal, null);
    assert.equal(llena.out.budget.status, "pending");
    assert.equal(llena.out.budget.headroomForAdditions, "15.90");

    const nada = plan(exportadas.vacia, "900002");
    assert.equal(nada.status, 1, nada.err);
    assert.equal(nada.out.observedCartTotal, "0.00");
    assert.deepEqual(nada.out.lines.map((l) => [l.id, l.current, l.toAdd]), [["900002", 0, 1]]);

    const cumplida = plan(exportadas["dos-lineas"], "9000001", "--budget", "4,10");
    assert.equal(cumplida.status, 0, cumplida.err);
    assert.equal(cumplida.out.forecastTotal, "4.10");
    assert.equal(cumplida.out.budget.status, "within");
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
});

if (fallos > 0) {
  console.log(`\n${fallos} prueba(s) fallida(s)`);
  process.exit(1);
}
console.log("\ntodas las pruebas pasan");
