// Comprobaciones de la extensión sin navegador ni dependencias: forma del
// manifiesto, ficheros permitidos, sintaxis, APIs prohibidas y la
// comprobación de las direcciones de la cesta y de la ficha. Uso:
// node browser/test/check.mjs
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const dir = join(dirname(fileURLToPath(import.meta.url)), "..", "eroski-cart");
const leer = (f) => readFileSync(join(dir, f), "utf8");
let fallos = 0;
function prueba(nombre, fn) {
  try {
    fn();
    console.log(`ok   ${nombre}`);
  } catch (e) {
    fallos++;
    console.log(`FALLA ${nombre}\n     ${e.message.split("\n").join("\n     ")}`);
  }
}

const JS = ["cesta-url.js", "exportar.js", "ficha-url.js", "ficha.js", "popup.js", "reader.js", "sesion.js"];

prueba("solo los ficheros previstos", () => {
  assert.deepEqual(readdirSync(dir).sort(), [
    "LEEME.md",
    "LICENSE",
    "cesta-url.js",
    "exportar.js",
    "ficha-url.js",
    "ficha.js",
    "manifest.json",
    "plan.html",
    "plan.js",
    "popup.css",
    "popup.html",
    "popup.js",
    "reader.js",
    "sesion.js",
  ]);
});

prueba("manifiesto MV3 con activeTab y scripting y nada más", () => {
  const m = JSON.parse(leer("manifest.json"));
  assert.equal(m.manifest_version, 3);
  assert.deepEqual(m.permissions, ["activeTab", "scripting"]);
  const permitidas = [
    "manifest_version",
    "name",
    "version",
    "description",
    "minimum_chrome_version",
    "permissions",
    "action",
    "content_security_policy",
  ];
  // Sin host_permissions, optional_*, background (service worker),
  // content_scripts, web_accessible_resources ni externally_connectable.
  assert.deepEqual(Object.keys(m).filter((k) => !permitidas.includes(k)), []);
  assert.deepEqual(Object.keys(m.action).sort(), ["default_popup", "default_title"]);
  assert.equal(m.action.default_popup, "popup.html");
  const csp = m.content_security_policy.extension_pages;
  for (const d of ["default-src 'none'", "script-src 'self'", "connect-src 'none'", "form-action 'none'"]) {
    assert.ok(csp.includes(d), `la CSP no incluye ${d}`);
  }
});

prueba("popup.html sin scripts ni estilos en línea", () => {
  const html = leer("popup.html");
  const scripts = [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)];
  assert.deepEqual(
    scripts.map((s) => s[1].trim()),
    ['src="cesta-url.js"', 'src="ficha-url.js"', 'src="exportar.js"', 'src="popup.js"'],
  );
  assert.ok(scripts.every((s) => s[2].trim() === ""), "script con contenido");
  assert.doesNotMatch(html, /\son[a-z]+\s*=/i, "atributo de evento en línea");
  assert.doesNotMatch(html, /<style|\sstyle\s*=/i, "estilo en línea");
  assert.doesNotMatch(html, /https?:\/\//i, "recurso externo");
});

prueba("sintaxis de los scripts clásicos", () => {
  for (const f of JS) {
    new vm.Script(leer(f), { filename: f });
  }
});

// Lo que la extensión no hace. Se busca en el código sin comentarios.
const PROHIBIDO = [
  /\binnerHTML\b/,
  /\bouterHTML\b/,
  /\binsertAdjacentHTML\b/,
  /\bdocument\.write/,
  /\bDOMParser\b/,
  /\bfetch\s*\(/,
  /\bXMLHttpRequest\b/,
  /\bWebSocket\b/,
  /\bEventSource\b/,
  /\bsendBeacon\b/,
  /\bcookie/i,
  /\bstorage\b/i,
  /\bindexedDB\b/,
  /\beval\s*\(/,
  /\bFunction\s*\(/,
  /\bimport\s*\(/,
  /\blocation\s*\.\s*(assign|replace|reload)\b/,
  /\blocation\s*(\.\s*href\s*)?=[^=]/,
  /\bwindow\.open\b/,
  /\.submit\s*\(/,
  /\.click\s*\(/,
  /\bdispatchEvent\b/,
  /\bchrome\.(storage|cookies|downloads|runtime|webRequest|tabs\.(create|update|remove|sendMessage))\b/,
  /\bnavigator\.clipboard\b/,
  /\bpostMessage\b/,
  /\bsetAttribute\b/,
  /\.value\s*=[^=]/,
  /\bremove(Child)?\s*\(/,
];
const sinComentarios = (s) => s.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:"'])\/\/.*$/gm, "$1");

prueba("ninguna API de red, almacenamiento, navegación o escritura en la página", () => {
  for (const f of JS) {
    const codigo = sinComentarios(leer(f));
    for (const re of PROHIBIDO) {
      assert.doesNotMatch(codigo, re, `${f} usa ${re}`);
    }
  }
});

prueba("el popup solo inyecta los ficheros de un lector, en el marco principal y el mundo aislado", () => {
  const codigo = sinComentarios(leer("popup.js"));
  assert.equal(codigo.match(/executeScript/g).length, 1);
  assert.match(codigo, /frameIds:\s*\[0\]/);
  assert.match(codigo, /world:\s*"ISOLATED"/);
  assert.match(codigo, /files:\s*LECTORES\[tipo\],/);
  const lectores = codigo.match(/const LECTORES = (\{[^}]*\});/);
  assert.ok(lectores, "falta LECTORES");
  assert.deepEqual(JSON.parse(JSON.stringify(vm.runInNewContext(`(${lectores[1]})`))), {
    cesta: ["cesta-url.js", "sesion.js", "reader.js"],
    ficha: ["ficha-url.js", "sesion.js", "ficha.js"],
  });
  // El tipo sale solo de las dos comprobaciones de dirección.
  assert.match(codigo, /const tipo = esUrlDeCestaEroski\(url\) \? "cesta" : idFicha !== null \? "ficha" : null;/);
  assert.doesNotMatch(codigo, /allFrames/);
});


// La única salida es la descarga local que Brais pulsa: un enlace <a
// download> con una dirección blob: creada en el popup. Sin permiso de
// descargas, sin clic simulado y sin otra vía.
prueba("la única descarga es un enlace blob: del popup que pulsa Brais", () => {
  for (const f of JS) {
    const codigo = sinComentarios(leer(f));
    const esperadas = f === "popup.js" ? 1 : 0;
    assert.equal((codigo.match(/createObjectURL/g) || []).length, esperadas, `${f}: createObjectURL`);
    assert.equal((codigo.match(/\.download\s*=/g) || []).length, esperadas, `${f}: .download =`);
    assert.equal((codigo.match(/new Blob\(/g) || []).length, esperadas, `${f}: new Blob(`);
  }
  const popup = sinComentarios(leer("popup.js"));
  assert.match(popup, /enlace\.download = ARCHIVO;/);
  assert.match(popup, /const ARCHIVO = "lectura-cesta-eroski\.json";/);
  assert.match(popup, /type: "application\/json"/);
  // Cada lectura nueva suelta la anterior antes de leer.
  assert.match(popup, /async function leer\(\) \{\s*soltarLectura\(\);/);
});

// lecturaParaExportar en un contexto aislado, como lo carga el popup.
const exportar = (() => {
  const ctx = vm.createContext({});
  vm.runInContext(leer("exportar.js"), ctx);
  // Se pasa por JSON para comparar con objetos de este contexto.
  return {
    lectura: (r) => JSON.parse(JSON.stringify(ctx.lecturaParaExportar(r)) ?? "null"),
    texto: (l) => ctx.textoDeLectura(l),
  };
})();

const L1 = { id: "9000001", nombre: "Garbanzo cocido ficticio 400 g", cantidad: "1", importe: "1,35", porUnidad: true };
const L2 = { id: "900002", nombre: "Pan de molde ficticio 450 g", cantidad: "3", importe: "2,75", porUnidad: false };

prueba("exportación de una cesta completa: solo id, cantidad con punto e importe", () => {
  const r = exportar.lectura({ estado: "cesta", lineas: [L1, { ...L2, cantidad: "0001,250" }], total: "4,10" });
  assert.deepEqual(r, {
    divisa: "EUR",
    estado: "cesta",
    total: "4,10",
    lineas: [
      { id: "9000001", cantidad: "1", importe: "1,35" },
      { id: "900002", cantidad: "0001.250", importe: "2,75" },
    ],
  });
  assert.deepEqual(Object.keys(r), ["divisa", "estado", "total", "lineas"]);
  assert.doesNotMatch(JSON.stringify(r), /ficticio|nombre|porUnidad/);
});

prueba("exportación de una cesta vacía: total 0,00 y lineas []", () => {
  const r = exportar.lectura({ estado: "vacia" });
  assert.deepEqual(r, { divisa: "EUR", estado: "vacia", total: "0,00", lineas: [] });
  assert.equal(exportar.texto(r), '{\n  "divisa": "EUR",\n  "estado": "vacia",\n  "total": "0,00",\n  "lineas": []\n}\n');
});

prueba("sin exportación para lecturas parciales, otros estados o valores dudosos", () => {
  const casos = {
    parcial: { estado: "parcial", lineas: [L1, L2] },
    "parcial con total": { estado: "parcial", lineas: [L1, L2], total: "4,10" },
    "sin-sesion": { estado: "sin-sesion" },
    marcado: { estado: "marcado", motivo: "x" },
    bloqueo: { estado: "bloqueo" },
    fuera: { estado: "fuera" },
    cargando: { estado: "cargando" },
    error: { estado: "error" },
    nulo: null,
    texto: "cesta",
    "cesta sin total": { estado: "cesta", lineas: [L1] },
    "cesta con total 0,00": { estado: "cesta", lineas: [L1], total: "0,00" },
    "cesta sin líneas": { estado: "cesta", lineas: [], total: "4,10" },
    "total con punto": { estado: "cesta", lineas: [L1], total: "4.10" },
    "total de diez cifras": { estado: "cesta", lineas: [L1], total: "1.000.000.000,00" },
    "id con letras": { estado: "cesta", lineas: [{ ...L1, id: "A-7" }], total: "4,10" },
    "id de 13 cifras": { estado: "cesta", lineas: [{ ...L1, id: "1234567890123" }], total: "4,10" },
    "id repetido": { estado: "cesta", lineas: [L1, { ...L2, id: L1.id }], total: "4,10" },
    "cantidad cero": { estado: "cesta", lineas: [{ ...L1, cantidad: "0" }], total: "4,10" },
    "cantidad con punto": { estado: "cesta", lineas: [{ ...L1, cantidad: "1.5" }], total: "4,10" },
    "cantidad de cuatro decimales": { estado: "cesta", lineas: [{ ...L1, cantidad: "1,0001" }], total: "4,10" },
    "importe cero": { estado: "cesta", lineas: [{ ...L1, importe: "0,00" }], total: "4,10" },
    "importe ilegible": { estado: "cesta", lineas: [{ ...L1, importe: "1,3" }], total: "4,10" },
    "línea sin importe": { estado: "cesta", lineas: [{ id: "1", cantidad: "1" }], total: "4,10" },
    "línea nula": { estado: "cesta", lineas: [null], total: "4,10" },
  };
  for (const [nombre, r] of Object.entries(casos)) {
    assert.equal(exportar.lectura(r), null, nombre);
  }
});

// La ficha solo se muestra: ningún camino de la ficha llega a la exportación.
prueba("la lectura de una ficha no se exporta", () => {
  const codigo = sinComentarios(leer("popup.js"));
  const ficha = codigo.slice(codigo.indexOf("function pintarFicha("), codigo.indexOf("async function leer("));
  assert.ok(ficha.length > 0);
  assert.doesNotMatch(ficha, /bloqueGuardar|lecturaParaExportar|createObjectURL|download/);
  assert.equal(exportar.lectura({ estado: "ficha", id: "9000001", nombre: "x", precio: "1,35", divisa: "EUR", anterior: false }), null);
});

prueba("dirección de la ficha: solo /es/productdetail/<id>-<slug>/ exacta", () => {
  const ctx = vm.createContext({ URL });
  vm.runInContext(leer("ficha-url.js"), ctx);
  const id = ctx.idDeFichaEroski;
  const si = {
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo-cocido-ficticio-400-g/": "9000001",
    "https://supermercado.eroski.es:443/es/productdetail/1-x/": "1",
    "https://SUPERMERCADO.eroski.es/es/productdetail/123456789012-pan-450g/": "123456789012",
    "https://supermercado.eroski.es/es/productdetail/0900777-a/": "0900777",
  };
  const no = [
    "http://supermercado.eroski.es/es/productdetail/9000001-garbanzo/",
    "https://supermercado.eroski.es.example.com/es/productdetail/9000001-garbanzo/",
    "https://www.eroski.es/es/productdetail/9000001-garbanzo/",
    "https://supermercado.eroski.es:8443/es/productdetail/9000001-garbanzo/",
    "https://u:p@supermercado.eroski.es/es/productdetail/9000001-garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo",
    "https://supermercado.eroski.es/es/productdetail/9000001/",
    "https://supermercado.eroski.es/es/productdetail/9000001-/",
    "https://supermercado.eroski.es/es/productdetail/-garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/1234567890123-garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/%39000001-garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/９000001-garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/9000001-Garbanzo/",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo--cocido/",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/x/",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/?x=1",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/#precio",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/?",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/#",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/?#",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/%3F",
    "https://supermercado.eroski.es/es/productdetail/9000001-garbanzo/;jsessionid=1",
    "https://supermercado.eroski.es/eu/productdetail/9000001-garbanzo/",
    "https://supermercado.eroski.es/es/checkout/productdetail/9000001-garbanzo/",
    "https://supermercado.eroski.es/es/checkout/",
    "https://supermercado.eroski.es/es/mycart/checkout/",
    "https://supermercado.eroski.es/es/mycart/",
    "chrome-extension://abc/popup.html",
    "",
    "no es una url",
  ];
  for (const [u, esperado] of Object.entries(si)) assert.equal(id(u), esperado, u);
  for (const u of no) assert.equal(id(u), null, u);
  // Ninguna dirección es a la vez cesta y ficha.
  vm.runInContext(leer("cesta-url.js"), ctx);
  for (const u of Object.keys(si)) assert.equal(ctx.esUrlDeCestaEroski(u), false, u);
});

prueba("dirección de la cesta", () => {
  const ctx = vm.createContext({ URL });
  vm.runInContext(leer("cesta-url.js"), ctx);
  const es = ctx.esUrlDeCestaEroski;
  const si = [
    "https://supermercado.eroski.es/es/mycart/",
    "https://supermercado.eroski.es/es/mycart/?basketType=ALI",
    "https://supermercado.eroski.es:443/es/mycart/?basketType=ALI",
    "https://SUPERMERCADO.eroski.es/es/mycart/?",
  ];
  const no = [
    "http://supermercado.eroski.es/es/mycart/",
    "https://supermercado.eroski.es.example.com/es/mycart/",
    "https://www.eroski.es/es/mycart/",
    "https://supermercado.eroski.es:8443/es/mycart/",
    "https://u:p@supermercado.eroski.es/es/mycart/",
    "https://supermercado.eroski.es/es/mycart",
    "https://supermercado.eroski.es/es/mycart/checkout/",
    "https://supermercado.eroski.es/es/checkout/",
    "https://supermercado.eroski.es/es/myorders/",
    "https://supermercado.eroski.es/es/mycart/?basketType=OTRO",
    "https://supermercado.eroski.es/es/mycart/?basketType=ALI&basketType=ALI",
    "https://supermercado.eroski.es/es/mycart/?basketType=ALI&x=1",
    "https://supermercado.eroski.es/es/mycart/#x",
    "https://supermercado.eroski.es/es/mycart/;jsessionid=1",
    "chrome-extension://abc/popup.html",
    "",
    "no es una url",
  ];
  for (const u of si) assert.equal(es(u), true, u);
  for (const u of no) assert.equal(es(u), false, u);
});

if (fallos > 0) {
  console.log(`\n${fallos} comprobación(es) fallida(s)`);
  process.exit(1);
}
console.log("\ntodas las comprobaciones pasan");
