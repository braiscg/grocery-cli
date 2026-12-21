// Comprobaciones de la extensión sin navegador ni dependencias: forma del
// manifiesto, ficheros permitidos, sintaxis, APIs prohibidas y la
// comprobación de la dirección de la cesta. Uso: node browser/test/check.mjs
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

const JS = ["cesta-url.js", "popup.js", "reader.js"];

prueba("solo los ficheros previstos", () => {
  assert.deepEqual(readdirSync(dir).sort(), [
    "LEEME.md",
    "LICENSE",
    "cesta-url.js",
    "manifest.json",
    "popup.css",
    "popup.html",
    "popup.js",
    "reader.js",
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
    ['src="cesta-url.js"', 'src="popup.js"'],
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

prueba("el popup solo inyecta los dos ficheros del lector, en el marco principal y el mundo aislado", () => {
  const codigo = sinComentarios(leer("popup.js"));
  assert.equal(codigo.match(/executeScript/g).length, 1);
  assert.match(codigo, /frameIds:\s*\[0\]/);
  assert.match(codigo, /world:\s*"ISOLATED"/);
  assert.match(codigo, /files:\s*\["cesta-url\.js",\s*"reader\.js"\]/);
  assert.doesNotMatch(codigo, /allFrames/);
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
