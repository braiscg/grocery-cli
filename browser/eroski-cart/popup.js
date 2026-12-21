// Popup de la extensión. Al abrirse (el clic de Brais en el icono, que es lo
// que concede activeTab) comprueba que la pestaña activa es la cesta y, solo
// entonces, inyecta el lector en su marco principal. Todo se pinta con
// textContent; nada se guarda, se copia ni se envía por sí solo. Con una
// cesta completa ofrece un enlace «Guardar lectura» que, solo si Brais lo
// pulsa, descarga la lectura como archivo local (ver exportar.js).
"use strict";

const salida = document.getElementById("salida");
const ARCHIVO = "lectura-cesta-eroski.json";

// Dirección blob: de la lectura que se puede guardar. Se suelta en cada
// lectura nueva para que no quede disponible una anterior.
let enlaceLectura = null;

function soltarLectura() {
  if (enlaceLectura !== null) {
    URL.revokeObjectURL(enlaceLectura);
    enlaceLectura = null;
  }
}

// Enlace de descarga, solo para una cesta completa con valores validados.
// La lectura es la del momento de abrir el panel (o de pulsar «Volver a
// leer»): no se actualiza sola y no dice nada de la cesta después.
function bloqueGuardar(r) {
  const lectura = lecturaParaExportar(r);
  if (lectura === null) {
    return [];
  }
  enlaceLectura = URL.createObjectURL(new Blob([textoDeLectura(lectura)], { type: "application/json" }));
  const enlace = nodo("a", "Guardar lectura", "boton");
  enlace.id = "guardar";
  enlace.href = enlaceLectura;
  enlace.download = ARCHIVO;
  const hora = new Date().toLocaleTimeString("es-ES", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const caja = nodo("div", undefined, "guardar");
  caja.append(
    enlace,
    nodo(
      "p",
      `Lectura capturada al abrir el panel (o al pulsar «Volver a leer») a las ${hora}. No se actualiza sola: si cambias la cesta o de pestaña, ya no es la cesta vigente. Antes de aprobar cualquier cambio, vuelve a leer.`,
      "detalle",
    ),
    nodo("p", `Se descarga como ${ARCHIVO}, en tu carpeta de descargas. Solo lleva IDs, cantidades, importes y el total: ningún nombre.`, "detalle"),
  );
  return [caja];
}

function nodo(etiqueta, texto, clase) {
  const el = document.createElement(etiqueta);
  if (texto !== undefined) {
    el.textContent = texto;
  }
  if (clase) {
    el.className = clase;
  }
  return el;
}

function pintar(...hijos) {
  salida.replaceChildren(...hijos);
}

const MENSAJES = {
  fuera: [
    "info",
    "Esta pestaña no es tu cesta de Eroski.",
    "Abre https://supermercado.eroski.es/es/mycart/ en esta pestaña, con tu sesión iniciada, y vuelve a pulsar la extensión.",
  ],
  cargando: ["info", "La página aún se está cargando.", "Espera a que termine y pulsa «Volver a leer»."],
  "sin-sesion": [
    "aviso",
    "La página no muestra una sesión iniciada. No se ha leído la cesta.",
    "Esto no quiere decir que la cesta esté vacía. Inicia sesión en Eroski (con el código del SMS), abre la cesta y vuelve a pulsar.",
  ],
  bloqueo: [
    "aviso",
    "Eroski muestra una verificación o un bloqueo. No se ha leído nada.",
    "La extensión no hace nada más con esta página.",
  ],
  marcado: [
    "aviso",
    "La página no tiene la forma esperada. No se muestra la cesta para no dar datos dudosos.",
    "",
  ],
  error: ["aviso", "No se pudo leer la pestaña.", "Recarga la cesta y vuelve a pulsar la extensión."],
};

function pintarEstado(estado, motivo) {
  const [clase, titulo, detalle] = MENSAJES[estado] || MENSAJES.error;
  const caja = nodo("div", undefined, clase);
  caja.append(nodo("p", titulo));
  const extra = typeof motivo === "string" && motivo !== "" ? motivo : detalle;
  if (extra) {
    caja.append(nodo("p", extra, "detalle"));
  }
  pintar(caja);
}

// Con total === null es la vista parcial: hay líneas que la página no
// muestra y el total no se enseña.
function pintarCesta(lineas, total, extra) {
  const cuantas = `${lineas.length} ${lineas.length === 1 ? "línea" : "líneas"}`;
  const cabecera =
    total === null
      ? nodo("p", `Vista parcial: ${cuantas} comprobadas. La cesta podría tener más líneas que la página no muestra.`, "aviso")
      : nodo("p", `${cuantas} en la cesta.`, "ok");
  const tabla = nodo("table");
  const fila = nodo("tr");
  fila.append(nodo("th", "Producto"), nodo("th", "Cant.", "num"), nodo("th", "Importe", "num"));
  tabla.append(nodo("thead"));
  tabla.tHead.append(fila);
  const cuerpo = nodo("tbody");
  for (const l of lineas) {
    const tr = nodo("tr");
    const producto = nodo("td", l.nombre);
    producto.append(nodo("div", `ID ${l.id}`, "detalle"));
    const celda = nodo("td", `${l.importe} €`, "num");
    celda.append(
      nodo("div", l.porUnidad ? "precio por unidad" : "importe mostrado; no se sabe si es por unidad o por línea", "detalle"),
    );
    tr.append(producto, nodo("td", l.cantidad, "num"), celda);
    cuerpo.append(tr);
  }
  tabla.append(cuerpo);
  const pie =
    total === null
      ? nodo("p", "Total no mostrado: con líneas sin ver no se puede comprobar.", "detalle")
      : nodo("p", `Total que muestra Eroski: ${total} €`);
  pintar(cabecera, tabla, pie, ...extra);
}

function esTexto(v) {
  return typeof v === "string" && v !== "";
}

// El resultado viene del lector, pero se comprueba igual: si no tiene la
// forma exacta, se trata como error y no se pinta nada a medias.
function pintarResultado(r) {
  if (!r || typeof r !== "object" || typeof r.estado !== "string") {
    pintarEstado("error");
    return;
  }
  if (r.estado === "vacia") {
    pintar(nodo("p", "Tu cesta está vacía: 0 líneas y total 0,00 €.", "ok"), ...bloqueGuardar(r));
    return;
  }
  if (r.estado === "cesta" || r.estado === "parcial") {
    const lineasValidas =
      Array.isArray(r.lineas) &&
      r.lineas.length > 0 &&
      r.lineas.every((l) => l && esTexto(l.id) && esTexto(l.nombre) && esTexto(l.cantidad) && esTexto(l.importe) && typeof l.porUnidad === "boolean");
    if (lineasValidas && r.estado === "parcial" && r.total === undefined) {
      pintarCesta(r.lineas, null, []);
    } else if (lineasValidas && r.estado === "cesta" && esTexto(r.total)) {
      pintarCesta(r.lineas, r.total, bloqueGuardar(r));
    } else {
      pintarEstado("error");
    }
    return;
  }
  pintarEstado(r.estado, r.estado === "marcado" ? r.motivo : undefined);
}

async function leer() {
  soltarLectura();
  pintar(nodo("p", "Leyendo la pestaña…"));
  let pestana;
  try {
    [pestana] = await chrome.tabs.query({ active: true, currentWindow: true });
  } catch (_) {
    pintarEstado("error");
    return;
  }
  // Sin el clic de Brais, activeTab no da la dirección de la pestaña y esta
  // comprobación falla: no se inyecta nada.
  if (!pestana || typeof pestana.id !== "number" || !esUrlDeCestaEroski(pestana.url || "")) {
    pintarEstado("fuera");
    return;
  }
  let respuesta;
  try {
    respuesta = await chrome.scripting.executeScript({
      target: { tabId: pestana.id, frameIds: [0] },
      world: "ISOLATED",
      files: ["cesta-url.js", "reader.js"],
    });
  } catch (_) {
    // El mensaje de Chrome puede citar la dirección; no se muestra.
    pintarEstado("error");
    return;
  }
  pintarResultado(Array.isArray(respuesta) && respuesta.length === 1 ? respuesta[0].result : null);
}

document.getElementById("releer").addEventListener("click", leer);
leer();
