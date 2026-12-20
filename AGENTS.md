# Agentes en este fork

Fork de [jgalea/grocery-cli](https://github.com/jgalea/grocery-cli) (MIT) para comprar en Eroski con un agente personal.
Commit base: `4c6a270`. El brief completo está en `docs/eroski/brief.md`. El backlog son los issues de este repo,
agrupados en los milestones H1, H2 y H3.

## Cómo se trabaja

- Una rama por issue, `eroski/<n>-<slug>`, y una PR contra `main` de `braiscg/grocery-cli` que diga `Closes #<n>`.
- Nunca PRs, issues ni comentarios en `jgalea/grocery-cli`.
- Antes de pedir revisión: `make check` (gofmt, vet, test, build) y `govulncheck ./...` en verde.
- Los tests no tocan la red: HTML y JSON de Eroski guardados como fixtures en `testdata/`, sin datos personales.
- Cambios fuera de `internal/eroski/`, de la capa de escritura común o de la CI se justifican en la PR.

## Límites duros

- **Nunca se crea un pedido ni se paga.** Nada de reservar franjas de entrega, cancelar ni modificar pedidos ya hechos.
- **Carrito:** solo con plan aprobado. Cualquier cambio en la cesta de la cuenta real se revierte en la misma sesión y se verifica leyendo la cesta.
- **Credenciales:** las del servidor se leen solo con `sudo -n -u deployer eroski-credenciales`. Nunca en argumentos, prompts, logs, commits, PRs, issues ni salidas de test. Las cookies de sesión, fuera del repo y con permisos 0600.
  Brais dejó además una sesión iniciada en su navegador: `sudo -n -u deployer eroski-cookies` devuelve sus cookies en JSON (incluye `JSESSIONID` y la tienda de su zona). Sirve para T0 y T5; puede caducar en cualquier momento y no sustituye al login.
- **Sin sortear controles:** con Eroski no se usa `utls`, ni rotación de IP o user-agent, ni resolución de captchas. Si Eroski bloquea o pide captcha, se para y se documenta en el issue.
- **Ritmo:** como máximo una petición por segundo a Eroski. Nada de descargar el catálogo entero.
- **Datos personales** (nombre, dirección, pedidos, teléfono): no van a issues, PRs, logs ni fixtures.
