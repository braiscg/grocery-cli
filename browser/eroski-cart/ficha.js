// Lector de la ficha de producto. El popup lo inyecta en el marco principal
// de la pestaña activa, en el mundo aislado de la extensión, justo después de
// ficha-url.js y sesion.js, y solo cuando Brais pulsa la extensión. El valor
// de la última expresión es lo que recibe el popup.
//
// Qué lee: el ID de la dirección, el enlace canonical, el título de la ficha
// y el precio que la ficha marca como actual, con su divisa. Qué no lee:
// HTML en bruto, cookies, almacenamiento, el nombre del cliente, la tienda,
// la zona, el stock ni ningún otro texto de la página. No cambia el DOM, no
// hace peticiones y no navega.
//
// La estructura es la de dos fichas vistas con el navegador de Brais y
// revisadas offline: h1.description-title en div.description-text, hijo de
// div.product-description (dentro de .product-item-sheet), y un único
// .special-offer-price hijo directo de ese div, con .price-offer, un meta[itemprop=priceCurrency]
// con EUR y un span.price-now con tres hijos: la etiqueta accesible
// «ahora», span.offer-now[itemprop=price] y span.euro. Un .price-before con .offer-before[itemprop=price]
// es un importe anterior: no es el precio actual y no se devuelve.
//
// Ante cualquier duda devuelve un estado distinto de «ficha», con un motivo
// fijo que no cita nada de la página. No se recalculan ofertas ni se
// deducen tienda, zona, stock, peso ni coste final.
globalThis.leerFichaActual = () => {
  "use strict";

  const resultado = (estado, extra) => Object.assign({ estado }, extra);
  const marcado = (motivo) => resultado("marcado", { motivo });

  const idDeFicha = globalThis.idDeFichaEroski;
  if (typeof idDeFicha !== "function") {
    return resultado("error", { motivo: "No se cargó la comprobación de la dirección." });
  }
  // Segunda comprobación, ya dentro de la página: la pestaña pudo navegar
  // entre la comprobación del popup y la inyección.
  const id = window.top === window ? idDeFicha(location.href) : null;
  if (id === null) {
    return resultado("fuera");
  }
  if (document.readyState === "loading") {
    return resultado("cargando");
  }
  const sesion = globalThis.sesionEroski;
  const oculto = globalThis.ocultoEnMarcado;
  if (typeof sesion !== "function" || typeof oculto !== "function") {
    return resultado("error", { motivo: "No se cargó la comprobación de la sesión." });
  }
  const s = sesion();
  if (s.estado !== "ok") {
    return s;
  }

  const todos = (raiz, selector) => Array.from(raiz.querySelectorAll(selector));
  const texto = (el) => el.textContent.replace(/\s+/g, " ").trim();
  // Visible: ni él ni un antecesor llevan una marca de ocultación, la clase
  // visually-hidden, display none, opacidad 0 ni un recorte (clip o
  // clip-path); su visibilidad calculada es «visible» y ocupa más de un
  // píxel en cada dirección. La etiqueta «ahora» de price-now es hermana de
  // la cifra, no antecesora, así que su ocultación no cuenta aquí.
  const visible = (el) => {
    for (let p = el; p; p = p.parentElement) {
      const e = getComputedStyle(p);
      if (
        oculto(p) ||
        p.classList.contains("visually-hidden") ||
        e.display === "none" ||
        e.opacity === "0" ||
        (e.clip !== "auto" && e.clip !== "") ||
        (e.clipPath !== "none" && e.clipPath !== "")
      ) {
        return false;
      }
    }
    const caja = el.getBoundingClientRect();
    return getComputedStyle(el).visibility === "visible" && caja.width > 1 && caja.height > 1;
  };
  const dentro = (el, raiz) => raiz !== el && raiz.contains(el);

  // Identidad: un único canonical con exactamente la misma ruta (y por tanto
  // el mismo ID) que la pestaña. Se lee el atributo y no la propiedad href,
  // que convierte un href vacío o relativo en la dirección de la página.
  const canonicos = todos(document, 'link[rel~="canonical" i]');
  if (canonicos.length !== 1) {
    return marcado("La ficha no tiene un único enlace canonical.");
  }
  const canonico = (canonicos[0].getAttribute("href") || "").trim();
  if (idDeFicha(canonico) !== id || new URL(canonico).pathname !== location.pathname) {
    return marcado("El enlace canonical no coincide con la ficha abierta.");
  }
  // Título y precio de la misma descripción, con la forma de las fichas
  // observadas: h1.description-title dentro de div.description-text, hijo de
  // div.product-description, y el único .special-offer-price hijo directo
  // de ese mismo div.product-description, dentro de .product-item-sheet. Un
  // precio de una descripción hermana no se combina con este título.
  const titulos = todos(document, "h1.description-title");
  if (titulos.length !== 1 || titulos[0].children.length !== 0 || texto(titulos[0]) === "" || !visible(titulos[0])) {
    return marcado("La ficha no tiene un único título visible.");
  }
  const nombre = texto(titulos[0]);
  const textoDescripcion = titulos[0].parentElement;
  const descripcion = textoDescripcion && textoDescripcion.parentElement;
  const esDiv = (el, clase) => el !== null && el.localName === "div" && el.classList.contains(clase);
  if (!esDiv(textoDescripcion, "description-text") || !esDiv(descripcion, "product-description") || descripcion.closest(".product-item-sheet") === null) {
    return marcado("El título no está en la descripción del producto.");
  }
  const bloques = todos(document, ".special-offer-price");
  if (bloques.length !== 1 || bloques[0].parentElement !== descripcion) {
    return marcado("El precio no es el de la descripción del título.");
  }
  const bloque = bloques[0];
  if (todos(bloque, ".price-offer").length !== 1) {
    return marcado("La ficha no tiene un único bloque de precio.");
  }

  // itemprop es una lista de términos separados por espacios: se miran los
  // términos, no el valor entero. Cualquier término con «price» (price,
  // lowPrice, priceCurrency…) cuenta como una entidad de precio.
  const terminos = (el) => (el.getAttribute("itemprop") || "").split(/\s+/).filter((t) => t !== "");
  const soloTermino = (el, t) => {
    const ts = terminos(el);
    return ts.length === 1 && ts[0] === t;
  };
  const dePrecio = todos(document, "[itemprop]").filter((el) => terminos(el).some((t) => /price/i.test(t)));

  // Divisa: una única entidad priceCurrency en toda la página, un meta
  // dentro del bloque, solo con ese término y con EUR exacto.
  const divisas = dePrecio.filter((el) => terminos(el).includes("priceCurrency"));
  if (divisas.length !== 1 || divisas[0].localName !== "meta" || !soloTermino(divisas[0], "priceCurrency") || !dentro(divisas[0], bloque)) {
    return marcado("La ficha no declara una única divisa para el precio.");
  }
  if (divisas[0].getAttribute("content") !== "EUR") {
    return marcado("El precio no está en euros.");
  }

  // Precio actual: un único span.price-now y un único .offer-now en toda la
  // página, el segundo dentro del primero, sin hijos y con itemprop=price.
  const ahoras = todos(document, ".price-now");
  const ofertas = todos(document, ".offer-now");
  if (ahoras.length !== 1 || ofertas.length !== 1) {
    return marcado("La ficha muestra más de un precio actual, o ninguno.");
  }
  const ahora = ahoras[0];
  const oferta = ofertas[0];
  if (ahora.localName !== "span" || oferta.localName !== "span" || !dentro(ahora, bloque) || !dentro(oferta, ahora)) {
    return marcado("El precio actual no tiene la estructura esperada.");
  }
  if (!soloTermino(oferta, "price") || oferta.children.length !== 0) {
    return marcado("El precio actual no tiene la estructura esperada.");
  }
  if (oferta.closest(".price-before") !== null || ahora.closest(".price-before") !== null) {
    return marcado("El precio actual está dentro del importe anterior.");
  }

  // Toda entidad de precio de la página es la divisa, el precio actual o el
  // importe anterior de este mismo bloque, cada una con un solo término.
  // Otra (de otro producto, de referencia, lowPrice o repetida) hace ambiguo
  // cuál es el precio de la ficha.
  for (const el of dePrecio) {
    if (el === oferta || el === divisas[0]) {
      continue;
    }
    const antes = el.closest(".price-before");
    if (!soloTermino(el, "price") || !el.classList.contains("offer-before") || antes === null || !dentro(antes, bloque) || ahora.contains(el)) {
      return marcado("La ficha tiene otro precio que no se sabe a qué corresponde.");
    }
  }
  const anterior = todos(bloque, ".offer-before").length > 0;

  // Hijos directos de price-now, en orden y sin texto suelto: una etiqueta
  // accesible opcional (span.visually-hidden con el texto fijo «ahora», como
  // en las fichas observadas), la cifra y span.euro con «€». Cualquier otra
  // cosa (€/kg, 2 x, otra divisa, otra etiqueta o una segunda cifra) hace el
  // precio ambiguo.
  const sueltos = Array.from(ahora.childNodes).filter((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim() !== "");
  const hijos = Array.from(ahora.children);
  const etiqueta = hijos.length === 3 ? hijos[0] : null;
  const euro = hijos[hijos.length - 1];
  const etiquetaValida =
    etiqueta === null ||
    (etiqueta.localName === "span" && etiqueta.className === "visually-hidden" && etiqueta.children.length === 0 && etiqueta.textContent.trim() === "ahora");
  if (sueltos.length !== 0 || (hijos.length !== 2 && hijos.length !== 3) || !etiquetaValida || hijos[hijos.length - 2] !== oferta) {
    return marcado("El precio actual lleva texto o elementos adicionales.");
  }
  if (euro.localName !== "span" || euro.className !== "euro" || euro.children.length !== 0 || euro.textContent.trim() !== "€") {
    return marcado("El precio actual no lleva el símbolo del euro.");
  }
  const valor = oferta.textContent.trim();
  const IMPORTE = /^(?:0|[1-9][0-9]{0,2}(?:\.[0-9]{3}){0,2}),[0-9]{2}$/;
  if (!IMPORTE.test(valor) || valor === "0,00") {
    return marcado("El precio actual no es un importe positivo legible.");
  }
  // La etiqueta accesible está oculta a propósito; la cifra y el euro, no.
  // Solo se miran ellos y sus antecesores, nunca sus hermanos.
  if (!visible(oferta) || !visible(euro)) {
    return marcado("El precio actual está oculto en la página.");
  }

  return resultado("ficha", { id, nombre, precio: valor, divisa: "EUR", anterior });
};
leerFichaActual();
