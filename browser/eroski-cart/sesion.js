// Señal de sesión y marcas de ocultación, comunes a los dos lectores (cesta y
// ficha). El popup lo inyecta antes de cada lector, en el marco principal y
// el mundo aislado. Se carga como script clásico, así que no puede usar
// import ni export.
"use strict";

// Marcas que ocultan un elemento o lo sacan de la interacción. Son las
// mismas que exige el núcleo en Go; se miran en el marcado y no en el
// estilo calculado, porque el menú de la cuenta puede estar plegado.
globalThis.ocultoEnMarcado = function ocultoEnMarcado(el) {
  const CLASES_OCULTAS = ["hidden", "hide", "d-none", "visibility-none", "sr-only"];
  return (
    el.hasAttribute("hidden") ||
    el.hasAttribute("inert") ||
    (el.getAttribute("aria-hidden") || "").trim().toLowerCase() === "true" ||
    /(display\s*:\s*none|visibility\s*:\s*hidden)/i.test(el.getAttribute("style") || "") ||
    CLASES_OCULTAS.some((c) => el.classList.contains(c))
  );
};

// Devuelve { estado: "ok" } solo con una señal positiva de sesión; si no,
// el estado que debe devolver el lector («bloqueo», «sin-sesion» o
// «marcado» con un motivo fijo que no cita la página).
//
// Señal positiva: un único bloque login-check dentro del <header> hijo de
// <body>, con un único enlace HTTPS de cierre de sesión del área de cliente
// y nada oculto entre el enlace y la raíz. Del enlace solo se miran
// protocolo, host y ruta; nunca se devuelve.
globalThis.sesionEroski = function sesionEroski() {
  if (document.querySelector('base[href*="/recaptcha/challengepage"]')) {
    return { estado: "bloqueo" };
  }
  const bloques = Array.from(document.querySelectorAll(".login-check"));
  if (bloques.length > 1) {
    return { estado: "marcado", motivo: "Hay más de un bloque de sesión en la cabecera." };
  }
  if (bloques.length === 0) {
    return { estado: "sin-sesion" };
  }
  let enCabecera = false;
  for (let p = bloques[0].parentElement; p; p = p.parentElement) {
    if (p.localName === "header" && p.parentElement === document.body) {
      enCabecera = true;
    }
  }
  if (!enCabecera) {
    return { estado: "sin-sesion" };
  }
  const cierres = Array.from(bloques[0].querySelectorAll("a[href]")).filter(
    // origin incluye el puerto: https://areacliente.eroski.es:8443 no vale.
    (a) => a.origin === "https://areacliente.eroski.es" && a.username === "" && a.password === "" && a.pathname === "/areacliente/es/logout",
  );
  if (cierres.length > 1) {
    return { estado: "marcado", motivo: "Hay más de un enlace de cierre de sesión." };
  }
  if (cierres.length === 0) {
    return { estado: "sin-sesion" };
  }
  for (let el = cierres[0]; el; el = el.parentElement) {
    if (globalThis.ocultoEnMarcado(el)) {
      return { estado: "sin-sesion" };
    }
  }
  return { estado: "ok" };
};

// Solo controles visibles, habilitados y dentro del formulario del producto.
globalThis.controlDisponible = (control, ruta) => {
  const form = control.closest("form");
  if (!form) return false;
  const destino = new URL(form.action);
  if (destino.origin !== location.origin ||
      !(destino.pathname === location.pathname || destino.pathname.startsWith(ruta + ".")) ||
      destino.username || destino.password || destino.hash) return false;
  for (let e = control; e; e = e.parentElement) {
    const estilo = getComputedStyle(e);
    if (globalThis.ocultoEnMarcado(e) || e.matches('[disabled],:disabled,.disabled,[aria-disabled="true" i]') ||
        estilo.opacity === "0" || estilo.visibility !== "visible" || estilo.pointerEvents === "none") return false;
  }
  const rect = control.getBoundingClientRect();
  return rect.width > 1 && rect.height > 1;
};


// Rechaza formularios o controles dentro de otro bloque de producto.
globalThis.controlDelProducto = (control, bloque, id) => {
  const selector = '[id^="item-list-"],[id^="item-basket-"]';
  const marco = ".product-item-sheet,.shopping-cart-item";
  if (!bloque || control.closest(selector) !== bloque || bloque.parentElement.closest(selector) ||
      bloque.querySelector(selector) || control.closest(marco) !== bloque.closest(marco) ||
      document.querySelectorAll("#" + CSS.escape(bloque.id)).length !== 1) return false;
  const atributos = ["data-productid","data-product-id"];
  const alcance = bloque.closest(marco);
  if (!alcance) return false;
  for (const e of [alcance, ...alcance.querySelectorAll("[data-productid],[data-product-id]")]) {
    if (atributos.some(attr => e.hasAttribute(attr) && e.getAttribute(attr) !== id)) return false;
  }
  return true;
};
