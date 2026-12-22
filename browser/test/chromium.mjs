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
// Los ficheros de cada lector, concatenados en el orden en que los inyecta
// el popup (LECTORES en popup.js).
const concatenar = (...fs) => fs.map((f) => readFileSync(join(extension, f), "utf8")).join("\n");
const lector = concatenar("cesta-url.js", "sesion.js", "reader.js");
const lectorFicha = concatenar("ficha-url.js", "sesion.js", "ficha.js");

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


// --- 1b. El lector de ficha sobre fixtures, en una página normal -------------

const FICHA = "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo-cocido-ficticio-400-g/";
const RUTA_FICHA = new URL(FICHA).pathname;
const ficha = fixture("product_detail.html");
const ETIQUETA = '<span class="visually-hidden">ahora</span>';
const AHORA = `<span class="price-now">${ETIQUETA}<span class="offer-now" itemprop="price">1,35</span> <span class="euro">€</span></span>`;
const enAhora = (de, a) => cambia(ficha, AHORA, cambia(AHORA, de, a));
const ANTES = '<span class="price-before"><span class="offer-before" itemprop="price">1,60</span> <span class="euro">€</span></span>';
const CANON = `<link rel="canonical" href="${FICHA}">`;
const LEIDA = { estado: "ficha", id: "9000001", nombre: "Garbanzo cocido ficticio 400 g", precio: "1,35", divisa: "EUR", anterior: false };
const conAnterior = cambia(ficha, AHORA, ANTES + AHORA);
const relacionado = (precio) =>
  `<div class="related"><div class="product-description"><p>Otro producto ficticio</p>${precio}</div></div></body>`;
// El bloque de precio de la fixture, tal cual.
const BLOQUE = ficha.slice(ficha.indexOf('<div class="special-offer-price">'), ficha.indexOf('<p class="price-product-unit">'));
assert.ok(BLOQUE.trimEnd().endsWith("</div>"));
// Mueve el bloque de precio a una descripción hermana, con o sin otro título.
const hermana = (titulo) =>
  cambia(cambia(ficha, BLOQUE, ""), "</div>\n  </div>\n</div>\n</body>", `</div>\n    <div class="product-description">${titulo}${BLOQUE}</div>\n  </div>\n</div>\n</body>`);
const RECORTE = "<style>.x-recorte{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)}</style></head>";

const casosFicha = [
  ["precio exacto", FICHA, () => ficha, LEIDA],
  ["precio con millares", FICHA, () => cambia(ficha, ">1,35<", ">1.234,56<"), { ...LEIDA, precio: "1.234,56" }],
  ["precio sin espacio antes del euro", FICHA, () => enAhora("</span> <span", "</span><span"), LEIDA],
  ["precio sin la etiqueta accesible", FICHA, () => enAhora(ETIQUETA, ""), LEIDA],
  ["etiqueta accesible con display none: la ocultación no pasa a la cifra", FICHA, () => enAhora(ETIQUETA, '<span class="visually-hidden" style="display:none">ahora</span>'), LEIDA],
  ["precio anterior separado: no se usa", FICHA, () => conAnterior, { ...LEIDA, anterior: true }],
  ["precio anterior después del actual", FICHA, () => cambia(ficha, AHORA, AHORA + ANTES), { ...LEIDA, anterior: true }],
  ["precio de referencia por kilo fuera del precio: no se confunde", FICHA, () => ficha, LEIDA],
  // Identidad y dirección.
  ["sin canonical", FICHA, () => cambia(ficha, CANON, ""), { estado: "marcado" }],
  ["dos canonical", FICHA, () => cambia(ficha, CANON, CANON + CANON), { estado: "marcado" }],
  ["canonical de otro ID", FICHA, () => cambia(ficha, CANON, CANON.replace("9000001-", "9000002-")), { estado: "marcado" }],
  ["canonical con otro slug", FICHA, () => cambia(ficha, CANON, CANON.replace("garbanzo-", "lenteja-")), { estado: "marcado" }],
  ["canonical en otro host", FICHA, () => cambia(ficha, CANON, CANON.replace("supermercado.eroski.es", "supermercado.example.com")), { estado: "marcado" }],
  ["canonical relativo", FICHA, () => cambia(ficha, CANON, `<link rel="canonical" href="${RUTA_FICHA}">`), { estado: "marcado" }],
  ["canonical vacío", FICHA, () => cambia(ficha, CANON, '<link rel="canonical" href="">'), { estado: "marcado" }],
  ["canonical con parámetros", FICHA, () => cambia(ficha, CANON, CANON.replace('/">', '/?x=1">')), { estado: "marcado" }],
  ["sin título", FICHA, () => cambia(ficha, '<h1 class="description-title">', '<h1 class="otro">'), { estado: "marcado" }],
  ["dos títulos", FICHA, () => cambia(ficha, "</h1>", '</h1><h1 class="description-title">Otro</h1>'), { estado: "marcado" }],
  ["dirección con parámetros", FICHA + "?x=1", () => ficha, { estado: "fuera" }],
  ["dirección con «?» vacío", FICHA + "?", () => ficha, { estado: "fuera" }],
  ["dirección con «#» vacío", FICHA + "#", () => ficha, { estado: "fuera" }],
  ["dirección con puerto 443", "https://supermercado.eroski.es:443" + RUTA_FICHA, () => ficha, LEIDA],
  ["ruta de checkout", "https://supermercado.eroski.es/es/checkout/", () => ficha, { estado: "fuera" }],
  ["ficha bajo checkout", "https://supermercado.eroski.es/es/checkout/productdetail/9000001-garbanzo-cocido-ficticio-400-g/", () => ficha, { estado: "fuera" }],
  ["la cesta no es una ficha", CESTA, () => ficha, { estado: "fuera" }],
  // Sesión y bloqueo: sin dato de precio.
  ["sin sesión", FICHA, () => cambia(ficha, 'class="login-check"', 'class="user-bar"'), { estado: "sin-sesion" }],
  ["cierre de sesión oculto", FICHA, () => cambia(ficha, '<a class="checkinout-button', '<a hidden class="checkinout-button'), { estado: "sin-sesion" }],
  ["captcha en la dirección de la ficha", FICHA, () => fixture("captcha.html"), { estado: "bloqueo" }],
  // Varios precios.
  ["solo el importe anterior", FICHA, () => cambia(ficha, AHORA, ANTES), { estado: "marcado" }],
  ["dos precios actuales", FICHA, () => cambia(ficha, AHORA, AHORA + AHORA), { estado: "marcado" }],
  ["dos cifras en el precio actual", FICHA, () => enAhora("</span> <span", '</span><span class="offer-now" itemprop="price">0,99</span> <span'), { estado: "marcado" }],
  ["etiqueta accesible con otro texto", FICHA, () => enAhora(">ahora<", ">antes<"), { estado: "marcado" }],
  ["etiqueta accesible con un importe", FICHA, () => enAhora(">ahora<", ">1,60 €<"), { estado: "marcado" }],
  ["etiqueta accesible con otra clase", FICHA, () => enAhora('class="visually-hidden"', 'class="label"'), { estado: "marcado" }],
  ["etiqueta accesible después de la cifra", FICHA, () => enAhora(`${ETIQUETA}<span class="offer-now" itemprop="price">1,35</span>`, `<span class="offer-now" itemprop="price">1,35</span>${ETIQUETA}`), { estado: "marcado" }],
  ["dos etiquetas accesibles", FICHA, () => enAhora(ETIQUETA, ETIQUETA + ETIQUETA), { estado: "marcado" }],
  ["precio actual dentro del importe anterior", FICHA, () => cambia(ficha, AHORA, `<span class="price-before">${AHORA}</span>`), { estado: "marcado" }],
  ["importe anterior dentro del precio actual", FICHA, () => enAhora("€</span></span>", `€</span>${ANTES}</span>`), { estado: "marcado" }],
  ["bloque de precio de otro producto", FICHA, () => cambia(ficha, "</body>", relacionado(`<div class="special-offer-price"><div class="price-offer">${AHORA.replace("1,35", "0,99")}</div></div>`)), { estado: "marcado" }],
  ["precio microdata de otro producto", FICHA, () => cambia(ficha, "</body>", relacionado('<span itemprop="price">0,99</span>')), { estado: "marcado" }],
  ["precio de referencia marcado como precio", FICHA, () => cambia(ficha, '<p class="price-product-unit">3,38 €/kg</p>', '<p class="price-product-unit"><span itemprop="price">3,38</span> €/kg</p>'), { estado: "marcado" }],
  ["bloque de precio fuera de la descripción", FICHA, () => cambia(cambia(ficha, '<div class="product-description">', '<div class="product-info">'), "</h1>", '</h1><div class="product-description"></div>'), { estado: "marcado" }],
  // Vínculo título-precio (revisión de c2f6f028).
  ["precio de una descripción hermana sin título", FICHA, () => hermana(""), { estado: "marcado" }],
  ["precio de una descripción hermana con su texto", FICHA, () => hermana('<div class="description-text"><p>Otro producto ficticio</p></div>'), { estado: "marcado" }],
  ["bloque de precio anidado, no hijo directo", FICHA, () => cambia(ficha, BLOQUE, `<div class="product-price">${BLOQUE}</div>`), { estado: "marcado" }],
  ["título fuera de description-text", FICHA, () => cambia(ficha, '<div class="description-text">', '<div class="description-other">'), { estado: "marcado" }],
  ["descripción fuera de product-item-sheet", FICHA, () => cambia(ficha, '<div class="product-item-sheet">', '<div class="product-other">'), { estado: "marcado" }],
  // Cantidades, peso y divisa.
  ["precio por kilo en el precio actual", FICHA, () => enAhora("€</span></span>", "€</span>/kg</span>"), { estado: "marcado" }],
  ["precio por kilo dentro del símbolo", FICHA, () => enAhora(">€<", ">€/kg<"), { estado: "marcado" }],
  ["cantidad delante del precio", FICHA, () => enAhora('<span class="price-now">', '<span class="price-now">2 x '), { estado: "marcado" }],
  ["moneda distinta en el meta", FICHA, () => cambia(ficha, 'content="EUR"', 'content="USD"'), { estado: "marcado" }],
  ["meta en minúsculas", FICHA, () => cambia(ficha, 'content="EUR"', 'content="eur"'), { estado: "marcado" }],
  ["sin meta de divisa", FICHA, () => cambia(ficha, '<meta itemprop="priceCurrency" content="EUR">', ""), { estado: "marcado" }],
  ["dos metas de divisa", FICHA, () => cambia(ficha, '<meta itemprop="priceCurrency" content="EUR">', '<meta itemprop="priceCurrency" content="EUR"><meta itemprop="priceCurrency" content="EUR">'), { estado: "marcado" }],
  ["meta de divisa fuera del bloque", FICHA, () => cambia(cambia(ficha, '<meta itemprop="priceCurrency" content="EUR">', ""), "</h1>", '</h1><meta itemprop="priceCurrency" content="EUR">'), { estado: "marcado" }],
  ["símbolo de otra divisa", FICHA, () => enAhora(">€<", ">$<"), { estado: "marcado" }],
  ["sin símbolo del euro", FICHA, () => enAhora(' <span class="euro">€</span>', ""), { estado: "marcado" }],
  ["euro como texto suelto", FICHA, () => enAhora('<span class="euro">€</span>', "€"), { estado: "marcado" }],
  ["símbolo del euro oculto", FICHA, () => enAhora('<span class="euro">', '<span class="euro" style="visibility:hidden">'), { estado: "marcado" }],
  // Formato.
  ["precio con punto decimal", FICHA, () => cambia(ficha, ">1,35<", ">1.35<"), { estado: "marcado" }],
  ["precio con un decimal", FICHA, () => cambia(ficha, ">1,35<", ">1,3<"), { estado: "marcado" }],
  ["precio cero", FICHA, () => cambia(ficha, ">1,35<", ">0,00<"), { estado: "marcado" }],
  ["precio con marcado dentro", FICHA, () => cambia(ficha, ">1,35<", "><b>1,35</b><"), { estado: "marcado" }],
  // Términos de itemprop (revisión de c2f6f028).
  ["otro precio con itemprop «price lowPrice»", FICHA, () => cambia(ficha, "</body>", relacionado('<span itemprop="price lowPrice">0,99</span>')), { estado: "marcado" }],
  ["otro precio con itemprop «lowPrice»", FICHA, () => cambia(ficha, "</body>", relacionado('<span itemprop="lowPrice">0,99</span>')), { estado: "marcado" }],
  ["otro precio con espacios en itemprop", FICHA, () => cambia(ficha, "</body>", relacionado('<span itemprop="  price ">0,99</span>')), { estado: "marcado" }],
  ["precio de referencia con varios términos", FICHA, () => cambia(ficha, '<p class="price-product-unit">3,38 €/kg</p>', '<p class="price-product-unit"><span itemprop="unitPrice price">3,38</span> €/kg</p>'), { estado: "marcado" }],
  ["cifra con dos términos", FICHA, () => enAhora('itemprop="price"', 'itemprop="price lowPrice"'), { estado: "marcado" }],
  ["divisa con dos términos", FICHA, () => cambia(ficha, 'itemprop="priceCurrency"', 'itemprop="priceCurrency currency"'), { estado: "marcado" }],
  ["segunda divisa con varios términos", FICHA, () => cambia(ficha, "</body>", relacionado('<meta itemprop="x priceCurrency" content="EUR">')), { estado: "marcado" }],
  ["importe anterior con dos términos", FICHA, () => cambia(ficha, AHORA, ANTES.replace('itemprop="price"', 'itemprop="price highPrice"') + AHORA), { estado: "marcado" }],
  ["precio sin itemprop", FICHA, () => cambia(ficha, '<span class="offer-now" itemprop="price">', '<span class="offer-now">'), { estado: "marcado" }],
  // Ocultación.
  ["precio actual con hidden", FICHA, () => cambia(ficha, '<span class="price-now">', '<span hidden class="price-now">'), { estado: "marcado" }],
  ["bloque de precio con display none", FICHA, () => cambia(ficha, '<div class="special-offer-price">', '<div class="special-offer-price" style="display:none">'), { estado: "marcado" }],
  ["precio con aria-hidden", FICHA, () => cambia(ficha, '<div class="price-offer">', '<div class="price-offer" aria-hidden="true">'), { estado: "marcado" }],
  ["precio oculto solo por CSS", FICHA, () => cambia(ficha, "</head>", "<style>.offer-now{visibility:hidden}</style></head>"), { estado: "marcado" }],
  // Recortes de accesibilidad (revisión de c2f6f028): solo la etiqueta «ahora»
  // puede estar oculta.
  ["cifra con clase visually-hidden", FICHA, () => enAhora('<span class="offer-now"', '<span class="offer-now visually-hidden"'), { estado: "marcado" }],
  ["euro con clase visually-hidden", FICHA, () => enAhora('<span class="euro">', '<span class="euro visually-hidden">'), { estado: "marcado" }],
  ["price-now con clase visually-hidden", FICHA, () => enAhora('<span class="price-now">', '<span class="price-now visually-hidden">'), { estado: "marcado" }],
  ["bloque de precio dentro de visually-hidden", FICHA, () => cambia(ficha, '<div class="price-offer">', '<div class="price-offer visually-hidden">'), { estado: "marcado" }],
  ["cifra recortada por CSS con otra clase", FICHA, () => cambia(enAhora('<span class="offer-now"', '<span class="offer-now x-recorte"'), "</head>", RECORTE), { estado: "marcado" }],
  ["bloque recortado por CSS con otra clase", FICHA, () => cambia(cambia(ficha, '<div class="price-offer">', '<div class="price-offer x-recorte">'), "</head>", RECORTE), { estado: "marcado" }],
  ["bloque con clip-path", FICHA, () => cambia(ficha, '<div class="price-offer">', '<div class="price-offer" style="clip-path: inset(50%)">'), { estado: "marcado" }],
  ["precio con opacidad 0", FICHA, () => cambia(ficha, '<div class="price-offer">', '<div class="price-offer" style="opacity:0">'), { estado: "marcado" }],
  ["cifra de tamaño cero", FICHA, () => cambia(ficha, "</head>", "<style>.offer-now{display:inline-block;width:0;overflow:hidden}</style></head>"), { estado: "marcado" }],
  ["precio actual oculto y anterior visible", FICHA, () => cambia(conAnterior, '<span class="price-now">', '<span class="price-now d-none">'), { estado: "marcado" }],
];

const navegador = await pw.chromium.launch({ executablePath: CHROMIUM, args: ARGS });
try {
  for (const [nombre, url, pagina, esperado, codigo] of [
    ...casos.map((c) => [...c, lector]),
    ...casosFicha.map(([n, ...resto]) => [`ficha: ${n}`, ...resto, lectorFicha]),
  ]) {
    await prueba(`lector: ${nombre}`, async () => {
      const context = await navegador.newContext();
      try {
        const u = new URL(url);
        const html = pagina();
        const ajenas = await servir(context, { [u.pathname + u.search]: html });
        const page = await context.newPage();
        await page.goto(url);
        const antes = await page.evaluate(() => document.documentElement.outerHTML);
        const r = await page.evaluate(codigo);
        assert.equal(r.estado, esperado.estado, JSON.stringify(r));
        if (esperado.estado === "marcado") {
          assert.equal(typeof r.motivo, "string");
          assert.doesNotMatch(r.motivo, /ficticio|900|https?:|[0-9],[0-9]/, "el motivo cita la página");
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

  await prueba("lector: no lee la ficha dentro de un iframe aunque el iframe sea una ficha", async () => {
    const context = await navegador.newContext();
    try {
      await servir(context, {
        "/es/productdetail/9000002-marco-ficticio/": `<!DOCTYPE html><iframe src="${RUTA_FICHA}"></iframe>`,
        [RUTA_FICHA]: ficha,
      });
      const page = await context.newPage();
      await page.goto("https://supermercado.eroski.es/es/productdetail/9000002-marco-ficticio/");
      const marco = page.frames().find((f) => f !== page.mainFrame());
      await marco.waitForLoadState();
      assert.equal(marco.url(), FICHA);
      assert.deepEqual(await marco.evaluate(lectorFicha), { estado: "fuera" });
      // Y la página que contiene el iframe no da un precio propio.
      assert.notEqual((await page.evaluate(lectorFicha)).estado, "ficha");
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

async function conExtension(ruta, fn, paginas = PAGINAS, trasReinicio) {
  const perfil = mkdtempSync(join(tmpdir(), "eroski-cart-perfil-"));
  const arrancar = () => pw.chromium.launchPersistentContext(perfil, {
    executablePath: CHROMIUM,
    headless: true,
    args: [...ARGS, `--disable-extensions-except=${ruta}`, `--load-extension=${ruta}`],
  });
  try {
    for (const ensayo of [fn, trasReinicio].filter(Boolean)) {
      const context = await arrancar();
      const errores = [];
      context.on("weberror", (e) => errores.push(String(e.error())));
      try {
        const ajenas = await servir(context, paginas);
        await ensayo(context, idDe(ruta));
        assert.deepEqual(ajenas, [], "peticiones fuera de las fixtures");
        assert.deepEqual(errores, [], "errores de JavaScript");
      } finally {
        await context.close();
      }
    }
  } finally {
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
    // cesta ni una ficha y no se inyecta nada.
    await page.getByText("Esta pestaña no es tu cesta ni una ficha de producto de Eroski.").waitFor();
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
      assert.match(fuera.texto, /Esta pestaña no es tu cesta ni una ficha de producto de Eroski\./);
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

async function conCopiaConHost(paginas, fn, trasReinicio) {
  const copia = realpathSync(mkdtempSync(join(tmpdir(), "eroski-cart-copia-")));
  try {
    cpSync(extension, copia, { recursive: true });
    const m = JSON.parse(readFileSync(join(copia, "manifest.json"), "utf8"));
    m.host_permissions = ["https://supermercado.eroski.es/*"];
    writeFileSync(join(copia, "manifest.json"), JSON.stringify(m));
    await conExtension(copia, fn, paginas, trasReinicio);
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
        assert.equal(await popup.locator("#salida a").count(), 0, url);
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

// --- 4. La ficha en el popup -------------------------------------------------
//
// Misma copia de prueba. El popup reconoce la ficha por la dirección, inyecta
// el lector de ficha y pinta ID, precio y EUR con el aviso de lo que falta
// por comprobar. Nunca ofrece «Guardar lectura» para una ficha.

await prueba("ficha en el popup: ID, precio actual y EUR, con zona, stock y coste final pendientes", async () => {
  await conCopiaConHost({ [RUTA_FICHA]: conAnterior }, async (context, id) => {
    const { cesta, popup } = await abrirPopup(context, id, FICHA);
    const texto = await textoPopup(popup);
    assert.match(texto, /Ficha de producto/);
    assert.match(texto, /Garbanzo cocido ficticio 400 g · ID 9000001/);
    assert.equal(await popup.locator("#precio").innerText(), "Precio mostrado ahora: 1,35 € (EUR)");
    const pendiente = await popup.locator("#pendiente").innerText();
    assert.match(pendiente, /Pendiente de comprobar/);
    assert.match(pendiente, /Tienda o zona/);
    assert.match(pendiente, /Stock/);
    assert.match(pendiente, /Coste final/);
    assert.match(texto, /importe anterior\. No se usa\./);
    assert.match(texto, /no se guarda y no se pasa al plan/);
    // Ni el importe anterior, ni el de referencia, ni el total de la cesta.
    assert.doesNotMatch(texto, /1,60|3,38|4,10/);
    assert.equal(await popup.locator("#guardar").count(), 0);
    assert.equal(await popup.locator("#salida a").count(), 0);
    const html = await popup.locator("#salida").evaluate((e) => e.innerHTML);
    assert.doesNotMatch(html, /<script|itemprop|offer-now/, "el popup copió marcado de la página");
    await cesta.close();
    await popup.close();
  });
});

await prueba("ficha en el popup: sin sesión, precio ambiguo, canonical discordante, captcha o checkout dejan el precio sin dato", async () => {
  const MULTIPLE = "/es/productdetail/9000003-multiple-ficticio/";
  const DISCORDANTE = "/es/productdetail/9000004-discordante-ficticio/";
  const OCULTO = "/es/productdetail/9000005-oculto-ficticio/";
  const BLOQUEO = "/es/productdetail/9000006-bloqueo-ficticio/";
  const HERMANA = "/es/productdetail/9000007-hermana-ficticio/";
  const RECORTADA = "/es/productdetail/9000008-recortada-ficticio/";
  const LOWPRICE = "/es/productdetail/9000009-lowprice-ficticio/";
  const canonDe = (html, ruta) => cambia(html, CANON, `<link rel="canonical" href="${ORIGEN}${ruta}">`);
  await conCopiaConHost(
    {
      [RUTA_FICHA]: cambia(ficha, 'class="login-check"', 'class="user-bar"'),
      [MULTIPLE]: canonDe(cambia(ficha, AHORA, AHORA + AHORA), MULTIPLE),
      [DISCORDANTE]: ficha,
      [OCULTO]: canonDe(cambia(ficha, '<span class="price-now">', '<span hidden class="price-now">'), OCULTO),
      [BLOQUEO]: fixture("captcha.html"),
      [HERMANA]: canonDe(hermana(""), HERMANA),
      [RECORTADA]: canonDe(enAhora('<span class="offer-now"', '<span class="offer-now visually-hidden"'), RECORTADA),
      [LOWPRICE]: canonDe(cambia(ficha, "</body>", relacionado('<span itemprop="price lowPrice">0,99</span>')), LOWPRICE),
      "/es/checkout/": ficha,
    },
    async (context, id) => {
      const esperado = [
        [RUTA_FICHA, /Precio sin dato: la página no muestra una sesión iniciada\./],
        [MULTIPLE, /Precio sin dato: la ficha no deja claro cuál es el precio actual\.[\s\S]*más de un precio actual/],
        [DISCORDANTE, /Precio sin dato: la ficha no deja claro cuál es el precio actual\.[\s\S]*canonical no coincide/],
        [OCULTO, /Precio sin dato: la ficha no deja claro cuál es el precio actual\.[\s\S]*oculto/],
        [BLOQUEO, /Eroski muestra una verificación o un bloqueo\. No se ha leído nada\./],
        [HERMANA, /Precio sin dato[\s\S]*no es el de la descripción del título/],
        [RECORTADA, /Precio sin dato[\s\S]*oculto/],
        [LOWPRICE, /Precio sin dato[\s\S]*otro precio/],
        ["/es/checkout/", /Esta pestaña no es tu cesta ni una ficha de producto de Eroski\./],
      ];
      for (const [ruta, re] of esperado) {
        const { cesta, popup } = await abrirPopup(context, id, ORIGEN + ruta);
        const texto = await textoPopup(popup);
        assert.match(texto, re, ruta);
        assert.doesNotMatch(texto, /Precio mostrado ahora|1,35/, ruta);
        assert.equal(await popup.locator("#salida a").count(), 0, ruta);
        await cesta.close();
        await popup.close();
      }
    },
  );
});

await prueba("mismo popup: la cesta sigue leyéndose y guardándose después de leer una ficha", async () => {
  await conCopiaConHost({ [RUTA_FICHA]: ficha, "/es/mycart/?basketType=ALI": dos }, async (context, id) => {
    const f = await abrirPopup(context, id, FICHA);
    assert.match(await textoPopup(f.popup), /Precio mostrado ahora: 1,35 €/);
    await f.cesta.close();
    await f.popup.close();
    const c = await abrirPopup(context, id, CESTA);
    assert.match(await textoPopup(c.popup), /2 líneas en la cesta\./);
    assert.equal(await guardar(c.popup), fixtureGo("lectura-cesta-dos-lineas.json"));
    await c.cesta.close();
    await c.popup.close();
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

await prueba("plan local: aprobación, revalidación, alta, aumento y recuperación", async () => {
  const ruta = RUTA_FICHA.replace("9000001","9000003");
  const otra = ficha.replaceAll("9000001","9000003").replace("</body>", `
    <script>
    const div = document.createElement("div");
    div.id = "item-list-9000003";
    div.innerHTML = '<form><input class="quantity" value="1"><a class="update toAddProduct">Añadir</a></form>';
    document.querySelector(".product-item-sheet").append(div);
    div.querySelector("a").onclick = () => document.body.dataset.altas = String(Number(document.body.dataset.altas || 0) + 1);
    </script></body>`);
  await conCopiaConHost({[RUTA_FICHA]:ficha,[ruta]:otra,"/es/mycart/?basketType=ALI":dos}, async (context,id) => {
    const cart = await context.newPage(), product = await context.newPage(), alta = await context.newPage();
    await cart.goto(CESTA);
    await product.goto(FICHA);
    await alta.goto(ORIGEN+ruta);
    const plan = await context.newPage();
    await plan.goto(`chrome-extension://${id}/plan.html`);
    const informe = plan.locator("#informe");
    await plan.locator("#lista").fill("9000001 2\n9000003 1");
    await plan.locator("#tienda").fill("Tienda ficticia");
    await plan.locator("#techo").fill("9,00");
    async function simular() {
      await plan.locator("#simular").click();
      await plan.waitForFunction(() => !document.querySelector("#simular").disabled);
    }
    async function aplicar() {
      await plan.locator("#confirmar").check();
      await plan.locator("#aplicar").click();
    }
    for (const caso of ["anidado", "deshabilitado"]) {
      await alta.locator("form").evaluate((form, caso) => {
        if (caso === "deshabilitado") form.querySelector("a").setAttribute("disabled","");
        else {
          const otro = document.createElement("div");
          otro.id = "item-list-9000004";
          form.replaceWith(otro);
          otro.append(form);
        }
      }, caso);
      await simular();
      assert.match(await informe.innerText(), /9000003[^\n]*pendiente/);
      assert.equal(await alta.locator("body").getAttribute("data-altas"),null);
      await alta.reload();
    }
    async function confirmarRecargaFixture() {
      const body = await cart.content();
      await cart.route(CESTA, route=>route.fulfill({contentType:"text/html",body}),{times:1});
      await cart.reload();
      await plan.locator("#actualizada").click();
    }
    async function recuperar(html) {
      await plan.locator("#restaurada").click();
      await plan.locator("#actualizada").waitFor();
      if (html !== undefined) {
        await cart.route(CESTA, route=>route.fulfill({contentType:"text/html", body:html}),{times:1});
        await cart.reload();
      }
      await plan.locator("#actualizada").click();
      await plan.waitForFunction(()=>!document.querySelector("#simular").disabled);
    }
    const conAlta = await cart.evaluate(() => {
      const doc = document.documentElement.cloneNode(true);
      const fila = doc.querySelector(".shopping-cart-item");
      fila.insertAdjacentHTML("afterend",fila.outerHTML.replaceAll("9000001","9000003"));
      doc.querySelector(".shopping-carts-lines").textContent="3";
      for (const e of doc.querySelectorAll(".shopping-cart__totalprice .price > span:first-child")) e.textContent="5,45";
      return "<!doctype html>"+doc.outerHTML;
    });
    // La ficha indica que se añadió el ID, pero al recargar la tienda devuelve la cesta inicial.
    await plan.locator("#lista").fill("9000003");
    await simular();
    await aplicar();
    await plan.locator("#actualizada").waitFor();
    assert.equal(await alta.locator("body").getAttribute("data-altas"),"1");
    await cart.reload();
    await plan.locator("#actualizada").click();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Resultado ambiguo"));
    assert.doesNotMatch(await informe.innerText(), /resto de cesta verificados/);
    await recuperar(); // La lectura ya consumida se rechaza.
    assert.doesNotMatch(await informe.innerText(), /Restauración verificada/);
    await recuperar(dos); // Una línea base fresca tampoco descarta el alta demorada.
    assert.match(await informe.innerText(), /escritura sigue bloqueada/);
    await simular();
    assert.equal(await plan.locator("#aplicar").isDisabled(),true);
    await recuperar(dos);
    assert.match(await informe.innerText(), /escritura sigue bloqueada/);
    assert.equal(await alta.locator("body").getAttribute("data-altas"),"1");
    await recuperar(conAlta);
    assert.match(await informe.innerText(), /Efecto del intento confirmado/);
    // Retirada provisional: la pantalla parece restaurada, la aplicación sigue devolviendo la unidad.
    await cart.locator("#item-basket-9000003").evaluate(e=>e.closest(".shopping-cart-item").remove());
    await cart.locator(".shopping-carts-lines").evaluate(e=>e.textContent="2");
    await cart.locator(".shopping-cart__totalprice .price > span:first-child").evaluateAll(es=>es.forEach(e=>e.textContent="4,10"));
    await recuperar();
    assert.doesNotMatch(await informe.innerText(), /Restauración verificada/);
    await recuperar(conAlta);
    assert.match(await informe.innerText(), /La cesta difiere de la inicial/);
    await recuperar(dos);
    assert.match(await informe.innerText(), /Restauración verificada/);
    await alta.reload();
    await plan.locator("#lista").fill("9000001 2\n9000003 1");
    await plan.locator("#techo").fill("5,00");
    await simular();
    assert.match(await informe.innerText(), /superior al techo/);
    await plan.locator("#techo").fill("9,00");
    await simular();
    assert.equal(await plan.locator("#aplicar").isDisabled(),true);
    await cart.locator(".shopping-cart__totalprice .price > span:first-child").evaluateAll(es=>es.forEach(e=>e.textContent="4,11"));
    await aplicar();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Parada"));
    assert.doesNotMatch(await informe.innerText(), /Intento/);
    await cart.reload();
    await simular();
    await product.locator(".offer-now").evaluate(e=>e.textContent="1,36");
    await aplicar();
    await informe.getByText("La cesta o una ficha cambió.",{exact:false}).waitFor();
    await product.reload();
    await simular();
    await alta.locator(".toAddProduct").evaluate(e=>e.setAttribute("aria-disabled","true"));
    await aplicar();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Parada"));
    await alta.reload();
    await simular();
    await cart.locator(".login-check").evaluate(e=>e.remove());
    await aplicar();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Parada"));
    await cart.reload();
    await cart.evaluate(()=>{
      document.querySelector("#item-basket-9000001 button.bootstrap-touchspin-up").onclick=()=>{
        document.querySelector("#item-basket-9000001 input").setAttribute("value","2");
        document.querySelector("#removeItemId9000001").dataset.currentQuantity="2";
        for (const e of document.querySelectorAll(".shopping-cart__totalprice .price > span:first-child")) e.textContent="5,45";
      };
    });
    await simular();
    await aplicar();
    await plan.locator("#actualizada").waitFor();
    assert.doesNotMatch(await informe.innerText(),/resto de cesta verificados/);
    await plan.locator("#actualizada").click();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Resultado incierto"));
    await plan.reload();
    await simular();
    assert.match(await informe.innerText(), /restauración del intento pendiente/);
    const reabierto = await context.newPage();
    await reabierto.goto(plan.url());
    await reabierto.locator("#simular").click();
    await reabierto.waitForFunction(()=>!document.querySelector("#simular").disabled);
    assert.match(await reabierto.locator("#informe").innerText(),/restauración del intento pendiente/);
    await reabierto.close();
    await cart.reload();
    const conAumento = dos.replace('value="1"', 'value="2"').replace('data-current-quantity="1"', 'data-current-quantity="2"').replaceAll("4,10","5,45");
    await recuperar(conAumento);
    assert.match(await informe.innerText(), /Efecto del intento confirmado/);
    await recuperar(dos);
    assert.match(await informe.innerText(), /Restauración verificada/);
    await plan.locator("#lista").fill("9000001 2\n9000003 1");
    await plan.locator("#tienda").fill("Tienda ficticia");
    await plan.locator("#techo").fill("9,00");
    await simular();
    await aplicar();
    await plan.locator("#actualizada").waitFor();
    await cart.evaluate(()=>{
      document.querySelector("#item-basket-9000001 input").setAttribute("value","2");
      document.querySelector("#removeItemId9000001").dataset.currentQuantity="2";
      for (const e of document.querySelectorAll(".shopping-cart__totalprice .price > span:first-child")) e.textContent="5,45";
    });
    await confirmarRecargaFixture();
    await plan.locator("#actualizada").waitFor();
    assert.match(await informe.innerText(),/5,45.*verificados/);
    assert.equal(await alta.locator("body").getAttribute("data-altas"),"1");
    await cart.evaluate(()=>{
      const fila = document.querySelector(".shopping-cart-item");
      fila.insertAdjacentHTML("afterend",fila.outerHTML.replaceAll("9000001","9000003").replace('value="2"','value="1"').replace('data-current-quantity="2"','data-current-quantity="1"'));
      document.querySelector(".shopping-carts-lines").textContent="3";
      for (const e of document.querySelectorAll(".shopping-cart__totalprice .price > span:first-child")) e.textContent="6,80";
    });
    await confirmarRecargaFixture();
    await plan.waitForFunction(()=>!document.querySelector("#simular").disabled);
    assert.match(await informe.innerText(),/6,80.*verificados/);
    const loteAplicado = await cart.content();
    await simular();
    assert.equal(await plan.locator("#aplicar").isDisabled(),true);
    await cart.reload();
    await recuperar();
    assert.match(await informe.innerText(), /Resultado incierto/);
    await recuperar(loteAplicado);
    assert.match(await informe.innerText(), /La cesta difiere de la inicial/);
    await recuperar(dos);
    assert.match(await informe.innerText(), /Restauración verificada/);
    // La primera línea y el total parecen correctos, pero cambió el precio de otra línea.
    await cart.evaluate(()=>{
      document.querySelector("#item-basket-9000001 button.bootstrap-touchspin-up").onclick=()=>{
        document.querySelector("#item-basket-9000001 input").setAttribute("value","2");
        document.querySelector("#removeItemId9000001").dataset.currentQuantity="2";
        for (const e of document.querySelectorAll(".shopping-cart__totalprice .price > span:first-child")) e.textContent="5,45";
        document.querySelectorAll(".product-price-cart .price > span:first-child")[1].textContent="2,74";
      };
    });
    await simular();
    await aplicar();
    await plan.locator("#actualizada").waitFor();
    await confirmarRecargaFixture();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("Resultado ambiguo"));
    await simular();
    assert.equal(await plan.locator("#aplicar").isDisabled(),true);
  }, async (context,id) => {
    const plan = await context.newPage();
    await plan.goto(`chrome-extension://${id}/plan.html`);
    await plan.locator("#simular").click();
    await plan.waitForFunction(()=>document.querySelector("#informe").textContent.includes("restauración del intento pendiente"));
    assert.equal(await plan.locator("#aplicar").isDisabled(),true);
  });
});

if (fallos > 0) {
  console.log(`\n${fallos} prueba(s) fallida(s)`);
  process.exit(1);
}
console.log("\ntodas las pruebas pasan");
