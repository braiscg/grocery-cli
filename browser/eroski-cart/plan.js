"use strict";

const el = (id) => document.getElementById(id);
const pausa = () => new Promise((resolve) => setTimeout(resolve, 1100));
const cents = (v) => Number(v.replaceAll(".", "").replace(",", ""));
const igual = globalThis.mismaLectura;
class Parada extends Error {}
const exigir = (ok, mensaje) => {
  if (!ok) throw new Parada(mensaje);
};
let aprobado,
  inicial,
  tabInicial,
  documentoIntento,
  incierta = false,
  ocupado = false;
function invalidar() {
  aprobado = null;
  el("confirmar").checked = false;
  el("aplicar").disabled = true;
}
for (const id of ["lista", "tienda", "techo"]) el(id).oninput = invalidar;
el("confirmar").onchange = () => {
  el("aplicar").disabled = !(aprobado && el("confirmar").checked);
};

async function documentoCesta(tabId) {
  const [r] = await chrome.scripting.executeScript({
    target: { tabId, frameIds: [0] },
    world: "ISOLATED",
    func: () => (globalThis.esUrlDeCestaEroski?.(location.href) ? performance.timeOrigin : null),
  });
  exigir(Number.isFinite(r.result), "Pestaña de cesta no verificable.");
  return r.result;
}
async function lector(tab, files) {
  const [r] = await chrome.scripting.executeScript({
    target: { tabId: tab, frameIds: [0] },
    world: "ISOLATED",
    files: ["exportar.js", ...files],
  });
  return r.result;
}
async function cesta(tab) {
  const r = await lector(tab, ["cesta-url.js", "sesion.js", "reader.js"]);
  exigir(lecturaParaExportar(r), "Cesta parcial, bloqueo, sesión caducada o lectura dudosa.");
  return r.estado === "vacia" ? { estado: "vacia", lineas: [], total: "0,00" } : r;
}
// En ficha solo se admite el control Añadir de una unidad con ID explícito.
// Si la tienda no muestra esta estructura, la línea queda pendiente.
function alta(ficha, ejecutar) {
  if (!globalThis.mismaLectura(globalThis.leerFichaActual(), ficha)) return false;
  const bloques = document.querySelectorAll(`.product-item-sheet #item-list-${ficha.id}`);
  if (
    bloques.length !== 1 ||
    bloques[0].closest(".product-item-sheet") !==
      document.querySelector("h1.description-title")?.closest(".product-item-sheet")
  )
    return false;
  const controles = bloques[0].querySelectorAll("form a.update.toAddProduct:not([href])");
  const cantidades = bloques[0].querySelectorAll("form input.quantity");
  if (
    controles.length !== 1 ||
    cantidades.length !== 1 ||
    cantidades[0].value !== "1" ||
    controles[0].closest("form") !== cantidades[0].form
  )
    return false;
  const b = controles[0];
  if (
    !globalThis.controlDisponible(b, "/es/productdetail") ||
    b.textContent.trim() !== "Añadir" ||
    !b.getClientRects().length ||
    getComputedStyle(b).visibility !== "visible" ||
    b.closest("[hidden],[inert],[aria-disabled=true],.disabled")
  )
    return false;
  if (ejecutar) b.click();
  return true;
}
async function controlAlta(tabId, ficha, ejecutar) {
  const [r] = await chrome.scripting.executeScript({
    target: { tabId, frameIds: [0] },
    world: "ISOLATED",
    func: alta,
    args: [ficha, ejecutar],
  });
  return r.result;
}
async function propuesta() {
  const tabs = await chrome.tabs.query({ currentWindow: true });
  const carts = tabs.filter((t) => esUrlDeCestaEroski(t.url));
  exigir(carts.length === 1, "Concede lectura en una única pestaña de cesta.");
  const tab = carts[0].id;
  const base = await cesta(tab);
  const techo = el("techo").value.trim(),
    tienda = el("tienda").value.trim();
  exigir(/^\d{1,7},\d{2}$/.test(techo) && tienda, "Indica tienda y techo (ej. 12,00).");
  const filas = [],
    vistos = new Set();
  for (const raw of el("lista").value.split("\n")) {
    const s = raw.split("#")[0].trim();
    if (!s) continue;
    const m = /^(\d{1,12})(?:\s+(\d{1,4}(?:\.\d{1,3})?))?$/.exec(s);
    exigir(m && !vistos.has(m[1]) && Number(m[2] || 1) > 0, "Objetivo incorrecto o duplicado.");
    const id = m[1],
      objetivo = Number(m[2] || 1);
    vistos.add(id);
    const linea = base.lineas.find((l) => l.id === id);
    const actual = linea ? Number(linea.cantidad.replace(",", ".")) : 0;
    const fichas = tabs.filter((t) => idDeFichaEroski(t.url) === id);
    let ficha;
    if (fichas.length === 1) {
      ficha = await lector(fichas[0].id, ["ficha-url.js", "sesion.js", "ficha.js"]);
      exigir(!["sin-sesion", "bloqueo"].includes(ficha?.estado), "Sesión o bloqueo en una ficha.");
    }
    const verificada = ficha?.estado === "ficha" && ficha.id === id;
    const disponible = verificada && !linea && (await controlAlta(fichas[0].id, ficha, false));
    const coincide =
      linea &&
      linea.nombre === ficha?.nombre &&
      (linea.importe === ficha.precio || cents(linea.importe) === cents(ficha.precio) * actual);
    const mas =
      coincide &&
      objetivo > actual &&
      (
        await chrome.scripting.executeScript({
          target: { tabId: tab, frameIds: [0] },
          world: "ISOLATED",
          func: pulsar,
          args: [id, base, false],
        })
      )[0].result;
    const accion =
      objetivo <= actual
        ? "objetivo cubierto"
        : verificada && (mas || disponible) && Number.isInteger(objetivo) && Number.isInteger(actual)
          ? "aumentar"
          : "pendiente";
    filas.push({
      id,
      nombre: verificada ? ficha.nombre : linea?.nombre,
      precio: verificada ? ficha.precio : null,
      actual,
      objetivo,
      accion,
      ficha: verificada ? fichas[0].url : null,
      tabFicha: verificada ? fichas[0].id : null,
      lectura: verificada ? ficha : null,
    });
  }
  exigir(filas.length, "Introduce al menos un objetivo.");
  return { tab, base, tienda, techo, filas };
}
function aumento(p) {
  return p.filas
    .filter((f) => f.accion === "aumentar")
    .reduce((n, f) => n + (f.objetivo - f.actual) * cents(f.precio), 0);
}
function mostrar(p) {
  return [
    `Tienda: ${p.tienda} · techo: ${p.techo} €`,
    `Cesta inicial: ${p.base.total} €`,
    ...p.base.lineas.map((l) => `  ${l.id} ${l.nombre} × ${l.cantidad} · importe ${l.importe} €`),
    ...p.filas.map(
      (f) =>
        `${f.id} ${f.nombre || "Sin verificar"} · ${f.precio || "?"} €/ud · ${f.actual} → ${f.objetivo}: ${f.accion}`,
    ),
    `Estimación: ${((cents(p.base.total) + aumento(p)) / 100).toFixed(2)} €. El total se comprobará en la cesta.`,
  ].join("\n");
}
// Se serializa en el mundo aislado. Relee en el mismo turno DOM que el clic.
function pulsar(id, esperado, ejecutar) {
  if (!globalThis.mismaLectura(globalThis.leerCestaActual(), esperado)) return false;
  const botones = document.querySelectorAll(`#item-basket-${id} form button.bootstrap-touchspin-up[type=button]`);
  if (botones.length !== 1) return false;
  const fila = botones[0].closest(".shopping-cart-item");
  if (!fila || !fila.querySelector(`#removeItemId${id}[data-productid="${id}"]`)) return false;
  const b = botones[0],
    rect = b.getBoundingClientRect();
  if (
    !globalThis.controlDisponible(b, "/es/mycart") ||
    b.textContent.trim() !== "+" ||
    b.matches(":disabled") ||
    b.closest("[inert],[aria-disabled=true],[hidden]") ||
    !rect.width ||
    !rect.height ||
    getComputedStyle(b).visibility !== "visible"
  )
    return false;
  if (ejecutar) b.click();
  return true;
}
async function trabajo(fn) {
  if (ocupado) return;
  ocupado = true;
  for (const id of ["lista", "tienda", "techo", "confirmar", "simular"]) el(id).disabled = true;
  try {
    await fn();
  } catch (e) {
    invalidar();
    el("informe").textContent +=
      "\nParada: " +
      (e instanceof Parada ? e.message : "lectura o acción incierta") +
      (incierta ? " No repitas el intento. Relee la cesta y comprueba la restauración." : "");
  } finally {
    ocupado = false;
    for (const id of ["lista", "tienda", "techo", "confirmar", "simular"]) el(id).disabled = false;
  }
}
el("simular").onclick = () =>
  trabajo(async () => {
    invalidar();
    exigir(!incierta, "Verifica primero la restauración del intento pendiente.");
    el("informe").textContent = "";
    const p = await propuesta();
    el("informe").textContent = mostrar(p);
    exigir(cents(p.base.total) + aumento(p) <= cents(p.techo), "Estimación superior al techo.");
    if (aumento(p) > 0) aprobado = p;
  });
el("aplicar").onclick = () =>
  trabajo(async () => {
    const p = aprobado;
    exigir(p && el("confirmar").checked, "Falta aprobación.");
    invalidar();
    await navigator.locks.request("cesta-eroski", { ifAvailable: true }, async (lock) => {
      exigir(lock, "Otra operación en curso.");
      let antes = p.base;
      for (const f of p.filas.filter((f) => f.accion === "aumentar")) {
        for (let n = f.actual; n < f.objetivo; n++) {
          const nuevo = await propuesta();
          const esperadas = p.filas.map((fila) => {
            const l = antes.lineas.find((l) => l.id === fila.id);
            const actual = l ? Number(l.cantidad.replace(",", ".")) : 0;
            return {
              ...fila,
              actual,
              accion: actual >= fila.objetivo ? "objetivo cubierto" : fila.accion,
            };
          });
          exigir(
            igual(nuevo, { ...p, base: antes, filas: esperadas }),
            "La cesta o una ficha cambió. Simula de nuevo.",
          );
          exigir(cents(antes.total) + cents(f.precio) <= cents(p.techo), "Techo insuficiente.");
          documentoIntento = await documentoCesta(p.tab);
          inicial = p.base;
          tabInicial = p.tab;
          incierta = true;
          el("restaurada").disabled = false;
          el("informe").textContent += `\nIntento ${f.id} → ${n + 1}. Pendiente de verificar.`;
          if (n === 0) {
            exigir(await controlAlta(f.tabFicha, f.lectura, true), "Alta sin control verificable.");
            await pausa();
            el("informe").textContent += " Actualiza la pestaña de cesta y vuelve aquí.";
            const continuar = el("actualizada");
            continuar.hidden = false;
            await new Promise((resolve) => {
              continuar.onclick = resolve;
            });
            continuar.hidden = true;
          } else {
            const [r] = await chrome.scripting.executeScript({
              target: { tabId: p.tab, frameIds: [0] },
              world: "ISOLATED",
              func: pulsar,
              args: [f.id, antes, true],
            });
            exigir(r.result, "Control no verificado o cesta cambiada.");
            await pausa();
          }
          const despues = await cesta(p.tab);
          el("informe").textContent += ` Total leído: ${despues.total} €.`;
          const lineas = antes.lineas.map((l) =>
            l.id === f.id ? { ...l, cantidad: String(n + 1), porUnidad: false } : l,
          );
          if (n === 0)
            lineas.push({
              id: f.id,
              nombre: f.nombre,
              cantidad: "1",
              importe: f.precio,
              porUnidad: true,
            });
          const recibida = despues.lineas.find((l) => l.id === f.id);
          // El importe de la línea puede representar precio unitario o importe por línea.
          if (recibida && cents(recibida.importe) === cents(f.precio) * (n + 1))
            lineas.find((l) => l.id === f.id).importe = recibida.importe;
          if (cents(despues.total) > cents(p.techo)) {
            throw new Parada("El total leído supera el techo aprobado.");
          }
          exigir(
            despues.lineas.length === lineas.length &&
              lineas.every((l) =>
                igual(
                  l,
                  despues.lineas.find((x) => x.id === l.id),
                ),
              ) &&
              cents(despues.total) === cents(antes.total) + cents(f.precio),
            "Resultado ambiguo. Revisa y restaura antes de continuar.",
          );
          el("informe").textContent += " Cantidad y resto de cesta verificados.";
          antes = despues;
        }
      }
      incierta = false;
    });
  });
el("restaurada").onclick = () =>
  trabajo(async () => {
    const actual = await cesta(tabInicial);
    exigir(
      (await documentoCesta(tabInicial)) !== documentoIntento,
      "Actualiza primero la pestaña de cesta y vuelve a comprobar.",
    );
    if (igual(actual, inicial)) incierta = false;
    el("informe").textContent +=
      `\nTotal leído: ${actual.total} €. ${igual(actual, inicial) ? "Restauración verificada." : "La cesta difiere de la inicial."}`;
  });
