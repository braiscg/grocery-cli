// Lector de la cesta. El popup lo inyecta en el marco principal de la pestaña
// activa, en el mundo aislado de la extensión, justo después de cesta-url.js
// y solo cuando Brais pulsa la extensión. El valor de la última expresión es
// lo que recibe el popup.
//
// Qué lee: la estructura que describe docs/eroski/sesion-y-cesta.md (señal de
// sesión en la cabecera, contador y total de la cesta y, por línea, ID,
// nombre del producto, cantidad e importe). Qué no lee: HTML en bruto,
// cookies, almacenamiento, el nombre del cliente ni ningún otro texto de la
// página. No cambia el DOM, no hace peticiones y no navega.
//
// Ante cualquier duda devuelve un estado distinto de «cesta» y de «vacia»,
// con un motivo fijo que no cita nada de la página.
(() => {
  "use strict";

  const resultado = (estado, extra) => Object.assign({ estado }, extra);
  const marcado = (motivo) => resultado("marcado", { motivo });

  const esCesta = globalThis.esUrlDeCestaEroski;
  if (typeof esCesta !== "function") {
    return resultado("error", { motivo: "No se cargó la comprobación de la dirección." });
  }
  // Segunda comprobación, ya dentro de la página: la pestaña pudo navegar
  // entre la comprobación del popup y la inyección.
  if (window.top !== window || !esCesta(location.href)) {
    return resultado("fuera");
  }
  if (document.readyState === "loading") {
    return resultado("cargando");
  }
  if (document.querySelector('base[href*="/recaptcha/challengepage"]')) {
    return resultado("bloqueo");
  }

  const todos = (raiz, selector) => Array.from(raiz.querySelectorAll(selector));
  const texto = (el) => el.textContent.replace(/\s+/g, " ").trim();

  // Marcas que ocultan un elemento o lo sacan de la interacción. Son las
  // mismas que exige el núcleo en Go; se miran en el marcado y no en el
  // estilo calculado, porque el menú de la cuenta puede estar plegado.
  const CLASES_OCULTAS = ["hidden", "hide", "d-none", "visibility-none", "sr-only"];
  const ESTILO_OCULTO = /(display\s*:\s*none|visibility\s*:\s*hidden)/i;
  const oculto = (el) =>
    el.hasAttribute("hidden") ||
    el.hasAttribute("inert") ||
    (el.getAttribute("aria-hidden") || "").trim().toLowerCase() === "true" ||
    ESTILO_OCULTO.test(el.getAttribute("style") || "") ||
    CLASES_OCULTAS.some((c) => el.classList.contains(c));

  // Señal positiva de sesión: un único bloque login-check dentro del <header>
  // hijo de <body>, con un único enlace HTTPS de cierre de sesión del área de
  // cliente y nada oculto entre el enlace y la raíz. Del enlace solo se miran
  // protocolo, host y ruta; nunca se devuelve.
  const bloques = todos(document, ".login-check");
  if (bloques.length > 1) {
    return marcado("Hay más de un bloque de sesión en la cabecera.");
  }
  if (bloques.length === 0) {
    return resultado("sin-sesion");
  }
  let enCabecera = false;
  for (let p = bloques[0].parentElement; p; p = p.parentElement) {
    if (p.localName === "header" && p.parentElement === document.body) {
      enCabecera = true;
    }
  }
  if (!enCabecera) {
    return resultado("sin-sesion");
  }
  const cierres = todos(bloques[0], "a[href]").filter(
    // origin incluye el puerto: https://areacliente.eroski.es:8443 no vale.
    (a) => a.origin === "https://areacliente.eroski.es" && a.username === "" && a.password === "" && a.pathname === "/areacliente/es/logout",
  );
  if (cierres.length > 1) {
    return marcado("Hay más de un enlace de cierre de sesión.");
  }
  if (cierres.length === 0) {
    return resultado("sin-sesion");
  }
  for (let el = cierres[0]; el; el = el.parentElement) {
    if (oculto(el)) {
      return resultado("sin-sesion");
    }
  }

  // Importes con la forma estricta 1.234,56 y cantidades de hasta cuatro
  // cifras con, como mucho, tres decimales. Se devuelven como texto, tal y
  // como los muestra Eroski: no se suman ni se redondean.
  const IMPORTE = /^(?:0|[1-9][0-9]{0,2}(?:\.[0-9]{3})*),[0-9]{2}$/;
  const CANTIDAD = /^[0-9]{1,4}(?:,[0-9]{1,3})?$/;

  // Exactamente <... class="price"><span>1,35</span><span class="euro">€</span></...>:
  // dos hijos, la cifra y el símbolo del euro, sin más texto ni elementos.
  // Una segunda cifra, otra divisa o texto suelto hacen el importe ambiguo.
  const importe = (raiz) => {
    const cajas = todos(raiz, ".price");
    if (cajas.length !== 1) {
      return null;
    }
    const caja = cajas[0];
    const sueltos = Array.from(caja.childNodes).filter((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim() !== "");
    if (sueltos.length !== 0 || caja.children.length !== 2) {
      return null;
    }
    const [cifra, divisa] = caja.children;
    if (cifra.localName !== "span" || cifra.children.length !== 0 || cifra.classList.length !== 0) {
      return null;
    }
    if (divisa.localName !== "span" || divisa.className !== "euro" || divisa.children.length !== 0 || divisa.textContent.trim() !== "€") {
      return null;
    }
    const valor = cifra.textContent.trim();
    return IMPORTE.test(valor) ? valor : null;
  };

  const zonas = todos(document, '[id="basketTotalPriceZone"]');
  if (zonas.length !== 1) {
    return marcado("No se encuentra una única zona de total de la cesta.");
  }
  const contadores = todos(zonas[0], ".shopping-carts-lines");
  if (contadores.length !== 1 || !/^[0-9]{1,3}$/.test(contadores[0].textContent.trim())) {
    return marcado("No se entiende el número de líneas de la cesta.");
  }
  const declaradas = Number(contadores[0].textContent.trim());
  const totales = todos(zonas[0], ".shopping-cart-mobile");
  const total = totales.length === 1 ? importe(totales[0]) : null;
  if (total === null) {
    return marcado("No se entiende el total de la cesta.");
  }
  // La cabecera repite el total en otra caja. Si está, tiene que coincidir.
  for (const otra of todos(zonas[0], ".shopping-cart-inactive")) {
    if (importe(otra) !== total) {
      return marcado("La página muestra dos totales distintos.");
    }
  }

  // El contenedor de líneas es lo que distingue la página de la cesta. Si
  // falta, no se da la cesta por vacía.
  const contenedores = todos(document, "div.shopping-cart-content");
  if (contenedores.length !== 1) {
    return marcado("No se encuentra el contenedor de líneas de la cesta.");
  }
  const filas = todos(contenedores[0], "div.shopping-cart-item");
  if (todos(document, "div.shopping-cart-item").length !== filas.length) {
    return marcado("Hay líneas de cesta fuera del contenedor.");
  }
  // Solo cuentan y se leen las filas que la página muestra. Una fila está
  // oculta si ella o un antecesor lleva una marca de las de la sesión o si
  // su estilo calculado la quita (display: none en ella o en un antecesor,
  // visibility hidden o collapse). La posición no importa: una fila fuera
  // de la parte visible de la ventana sigue contando.
  const filaVisible = (fila) => {
    for (let el = fila; el; el = el.parentElement) {
      if (oculto(el) || getComputedStyle(el).display === "none") {
        return false;
      }
    }
    return getComputedStyle(fila).visibility === "visible";
  };
  const lineas = filas.filter(filaVisible);
  // En una cesta real el contador de la cabecera superaba las líneas
  // visibles sin coincidir con la suma de cantidades, así que no se sabe qué
  // cuenta. Con más contador que líneas solo se ofrece una vista parcial;
  // con menos, la página contradice la cesta.
  if (lineas.length > declaradas) {
    return marcado("La página muestra más líneas de las que declara la cesta.");
  }
  if (lineas.length === 0) {
    if (declaradas > 0) {
      return marcado("La cabecera indica que hay líneas, pero la página no muestra ninguna.");
    }
    return total === "0,00" ? resultado("vacia") : marcado("Cesta sin líneas con un total distinto de cero.");
  }
  const parcial = lineas.length < declaradas;

  const leidas = [];
  const vistos = new Set();
  for (const linea of lineas) {
    const bloquesCantidad = todos(linea, '[id^="item-basket-"]');
    const quitar = todos(linea, "a.remove-item-shopping-btn");
    if (bloquesCantidad.length !== 1 || quitar.length !== 1) {
      return marcado("Una línea no tiene la estructura esperada.");
    }
    const id = bloquesCantidad[0].id.slice("item-basket-".length);
    if (!/^[0-9]{1,12}$/.test(id) || quitar[0].getAttribute("data-productid") !== id) {
      return marcado("El ID de producto de una línea no es coherente.");
    }
    if (vistos.has(id)) {
      return marcado("Un producto aparece dos veces.");
    }
    vistos.add(id);

    // La cantidad sale de dos sitios del marcado y deben coincidir. Si la
    // caja tiene otro valor, alguien la está editando y la cesta del
    // servidor puede ser otra: se avisa en vez de elegir.
    const cajas = todos(bloquesCantidad[0], "input.quantity");
    if (cajas.length !== 1) {
      return marcado("Una línea no tiene una única caja de cantidad.");
    }
    const cantidad = (cajas[0].getAttribute("value") || "").trim();
    if (cantidad !== (quitar[0].getAttribute("data-current-quantity") || "").trim()) {
      return marcado("La cantidad de una línea es ambigua.");
    }
    if (cajas[0].value.trim() !== cantidad) {
      return marcado("La cantidad de una línea se está editando en la página. Espera a que se guarde y vuelve a leer.");
    }
    if (!CANTIDAD.test(cantidad) || Number(cantidad.replace(",", ".")) <= 0) {
      return marcado("La cantidad de una línea no es un número positivo.");
    }

    const descripciones = todos(linea, ".product-description");
    if (descripciones.length !== 1) {
      return marcado("Una línea no tiene una única descripción.");
    }
    // El nombre es el único párrafo hijo directo de la descripción, solo
    // con texto. Los párrafos anidados (detalles y ofertas) no cuentan; con
    // dos párrafos directos no se sabe cuál es el nombre.
    const parrafos = todos(descripciones[0], ":scope > p");
    const nombre = parrafos.length === 1 && parrafos[0].children.length === 0 ? texto(parrafos[0]) : "";
    if (nombre === "") {
      return marcado("Una línea no tiene nombre de producto.");
    }

    const precios = todos(linea, ".product-price-cart");
    const mostrado = precios.length === 1 ? importe(precios[0]) : null;
    if (mostrado === null || mostrado === "0,00") {
      return marcado("Una línea no tiene un importe positivo legible.");
    }
    // Solo se observaron líneas de cantidad 1, donde el importe es el precio
    // por unidad. Con otra cantidad no se sabe si es por unidad o por línea.
    leidas.push({ id, nombre, cantidad, importe: mostrado, porUnidad: cantidad === "1" });
  }
  // En la vista parcial el total de la cabecera puede incluir líneas que no
  // se ven, así que no se devuelve.
  return parcial ? resultado("parcial", { lineas: leidas }) : resultado("cesta", { lineas: leidas, total });
})();
