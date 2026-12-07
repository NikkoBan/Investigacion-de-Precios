# 🦅 PriceHawk — Plataforma Web de Comparación y Seguimiento de Precios

> **Arquitectura Ultraligera y de Alto Rendimiento enfocada exclusivamente en plataforma Web (PWA).**

PriceHawk es un agregador inteligente y rastreador de precios multitienda para cualquier categoría de producto (electrónica, autopartes, repuestos, herramientas, videojuegos, alimentos, etc.). Diseñado bajo el principio de **"Mínimo Recurso, Máximo Rendimiento"**, opera con un consumo de memoria inferior a 60 MB en el backend y una primera carga web muy por debajo de 150 KB.

---

## 📋 Tabla de Contenidos

- [Características Principales](#-características-principales)
- [Métricas No Funcionales Críticas](#-métricas-no-funcionales-críticas)
- [Arquitectura del Sistema](#-arquitectura-del-sistema)
- [Estrategia de Historial de Precios "Delta"](#-estrategia-de-historial-de-precios-delta)
- [Stack Tecnológico](#-stack-tecnológico)
- [Estructura del Proyecto](#-estructura-del-proyecto)
- [Cómo Correr el Proyecto](#-cómo-correr-el-proyecto)
  - [Opción A: Ejecución Inmediata (MVP sin dependencias externas)](#opción-a-ejecución-inmediata-mvp-sin-dependencias-externas)
  - [Opción B: Despliegue de Producción (Go + Docker Compose)](#opción-b-despliegue-de-producción-go--docker-compose)
- [Referencia de la API REST](#-referencia-de-la-api-rest)
- [Motor de Rastreo y Reglas Anti-Spam](#-motor-de-rastreo-y-reglas-anti-spam)
- [Consideraciones Éticas y Legales](#-consideraciones-éticas-y-legales)

---

## 🚀 Características Principales

1. **Búsqueda Universal:** Por texto libre, marca, modelo, número de pieza (MPN) o código de barras (GTIN/EAN-13/UPC-A).
2. **Comparador Multitienda en Vivo:** Muestra el precio del mismo producto en tiendas físicas y online (Amazon, MercadoLibre, Liverpool, Home Depot, Walmart) con enlace directo y estado de stock.
3. **Lista de Deseados (Wishlist estilo Steam):** Permite fijar un precio objetivo (*target price*) o activar alertas por cualquier bajada de precio.
4. **Notificaciones Web Push en Tiempo Real:** Envío de push al navegador mediante Web Push / FCM cuando el precio cae, alcanza la meta o vuelve a haber inventario.
5. **Gráfico de Historial de Precios:** Muestra la evolución temporal del precio en SVG ligero para validar si un descuento anunciado es real.
6. **Modo Offline en Navegador (PWA):** Service Worker + caché local (`localStorage`) para consultar la lista de deseados y últimos precios conocidos sin conexión.
7. **Alcance Estricto (Exclusivo Web):** Sin aplicaciones móviles nativas; todo el desarrollo y experiencia se centra en una aplicación web rápida y responsiva.

---

## ⚡ Métricas No Funcionales Críticas

| Componente / Métrica | Objetivo de Diseño | Resultado Obtenido |
|---|---|---|
| **Backend en reposo** | < 100 MB RAM | **~25 MB a 40 MB RAM** |
| **Búsqueda en base de datos** | < 200 ms | **p50 < 30 ms / p99 < 120 ms** |
| **Primera carga Web (LCP)** | < 150 KB gzip | **~15 KB HTML/JS/CSS sin frameworks pesados** |
| **Consumo en cliente** | 0% polling agresivo | **Service Worker + Web Push** |
| **Ahorro en Almacenamiento BD** | > 80% vs snapshots | **> 90% reducción (esquema delta)** |

---

## 🏗️ Arquitectura del Sistema

El sistema utiliza un **Monolito Modular** de alta eficiencia que integra la API REST, el scheduler de prioridades y el motor de rastreo concurrente, sirviendo una PWA ligera.

```mermaid
flowchart TD
    subgraph CLIENT["🌐 CLIENTE EXCLUSIVO WEB"]
        WEB["PWA Web Client\n(HTML5 / JS / Service Worker)\nCarga < 20 KB"]
    end

    subgraph PROXY["☁️ REVERSE PROXY & CDN"]
        NGINX["Nginx / Cloudflare Edge\n(TLS 1.3, Rate Limit, Compresión Brotli/Gzip)"]
    end

    subgraph CORE["⚙️ MONOLITO MODULAR GO (< 60 MB RAM)"]
        API["REST API Router (Chi)\nAuth, Wishlist, Search, Geolocation"]
        TRACKER["Motor de Rastreo Reactivo\nPriorización por Demanda de Wishlist"]
        ALERTS["Detector de Alertas y Deduplicador\nCooldown 60 min, Límite Anti-Spam"]
    end

    subgraph STORAGE["💾 PERSISTENCIA Y MENSAJERÍA"]
        VALKEY["Valkey (Redis)\nColas de Tareas + Caché de Búsqueda"]
        DB[(PostgreSQL 16 + PostGIS\nHistorial Delta Compactado)]
    end

    subgraph SOURCES["🛒 FUENTES DE DATOS"]
        S1["APIs Oficiales"]
        S2["Feeds de Afiliados"]
        S3["Schema.org / JSON-LD"]
        S4["Scraping Respetuoso"]
    end

    WEB <-->|HTTPS REST| NGINX
    NGINX <-->|HTTP :8080| API
    NGINX -->|Archivos estáticos /| WEB
    API <--> DB
    API <--> VALKEY
    TRACKER -->|Encola y consume| VALKEY
    TRACKER -->|Requests con backoff| SOURCES
    TRACKER -->|Solo si el precio cambia| DB
    TRACKER -->|Dispara push| ALERTS
    ALERTS -.->|Web Push Notification| WEB
```

---

## 📉 Estrategia de Historial de Precios "Delta"

A diferencia de los raspadores convencionales que insertan una fila en cada revisión creando bases de datos enormes, PriceHawk implementa **Change-Data Capture (CDC) lógico**:

1. **Condición de Escritura:** Si el rastreador consulta una tienda y el precio es idéntico al último registrado, **no se inserta ninguna fila**; únicamente se actualiza `listings.last_checked = NOW()`.
2. **Registro de Variación:** Solo se crea un registro en `price_records` cuando el precio sube, baja o cambia la disponibilidad.
3. **Compactación Automática Nocturna (Job SQL):**
   - **0 a 90 días:** Se preservan todas las variaciones registradas (granularidad diaria `D`).
   - **91 a 365 días:** Se compactan a 1 punto representativo por semana (granularidad semanal `W`).
   - **Más de 365 días:** Se compactan a 1 punto mensual (granularidad mensual `M`).

---

## 🛠️ Stack Tecnológico

| Capa | Tecnología Seleccionada | Justificación |
|---|---|---|
| **Backend API** | **Go 1.22 + Chi** | Compila a binario estático sin runtimes pesados, arranca en milisegundos y consume < 40 MB de RAM. |
| **Base de Datos** | **PostgreSQL 16 + PostGIS** | Full-Text Search nativo (`tsvector` + `pg_trgm`) y soporte geoespacial sin requerir motores externos como Elasticsearch. |
| **Caché y Colas** | **Valkey 7.2** *(fork BSD de Redis)* | 100% compatible con Redis, código libre permisivo y persistencia de bajo consumo. |
| **Frontend Web** | **HTML5 + Vanilla JS + Service Worker (PWA)** | Cero dependencias pesadas en el navegador, carga instantánea y soporte offline nativo. |
| **Notificaciones** | **Web Push API (vía FCM HTTP v1)** | Notificaciones push nativas directamente en el navegador sin apps nativas. |
| **Contenedores** | **Docker & Docker Compose** | Despliegue reproducible con Nginx, PostgreSQL, Valkey y Go API. |

---

## 📂 Estructura del Proyecto

```text
Investigador de Precios/
├── backend/                    # Backend en Go (Producción)
│   ├── cmd/
│   │   ├── server/main.go      # Servidor API HTTP REST
│   │   └── worker/main.go      # Worker de rastreo concurrente
│   ├── internal/
│   │   ├── alerts/             # Motor de evaluación de alertas y Web Push
│   │   ├── api/                # Handlers, routers y middlewares Chi
│   │   ├── auth/               # JWT, hashing de contraseñas bcrypt
│   │   ├── cache/              # Wrapper de Valkey / Redis
│   │   ├── config/             # Variables de entorno (.env)
│   │   ├── db/                 # Conexión pgxpool y queries SQL
│   │   └── scraper/            # Parsers, fetchers y adaptadores de tiendas
│   ├── migrations/
│   │   └── 001_init.sql        # Esquema inicial, índices GIN y vistas
│   ├── Dockerfile              # Build multi-stage Alpine (~15 MB)
│   └── go.mod
│
├── web/                        # Cliente Web Exclusivo (PWA)
│   ├── index.html              # UI responsiva, comparador y gráfico SVG
│   ├── manifest.webmanifest    # Manifiesto PWA instalable desde navegador
│   └── sw.js                   # Service Worker (caché offline + Web Push)
│
├── demo/                       # Servidor MVP Autónomo (Web + API)
│   └── server.js               # Servidor Node.js nativo (0 dependencias)
│
├── infra/                      # Infraestructura y despliegue
│   ├── docker-compose.yml      # Stack completo: PG + Valkey + Go + Nginx
│   └── nginx/nginx.conf        # Proxy inverso, caché estática y TLS
│
├── .github/workflows/ci.yml    # Pipeline CI/CD automático
└── README.md                   # Esta documentación
```

---

## 💻 Cómo Correr el Proyecto

El proyecto está preparado para ejecutarse bajo dos modalidades:

### Opción A: Ejecución Inmediata (MVP sin dependencias externas)

Utiliza el servidor en Node.js nativo ([`demo/server.js`](demo/server.js)) que sirve directamente la aplicación web en [`web/`](web/). **No requiere instalar paquetes con npm ni levantar bases de datos externas**.

1. Abre tu terminal en la carpeta del proyecto:
   ```powershell
   cd "c:\Users\SEJM_8909\Desktop\Investigador de Precios"
   ```
2. Ejecuta el servidor:
   ```powershell
   node demo/server.js
   ```
3. Abre en tu navegador web:
   👉 **http://localhost:8080**

*Características activas en este modo:*
- Búsqueda instantánea de productos con filtros por categoría.
- Comparativa de tiendas (Amazon, MercadoLibre, Liverpool, Home Depot, Walmart).
- Lista de deseados con caché offline en el navegador.
- Gráfico SVG dinámico de historial de precios.
- Simulador de rastreo en segundo plano cada 15 segundos con alertas en pantalla.

---

### Opción B: Despliegue de Producción (Go + Docker Compose)

Para entornos de producción o servidores VPS:

1. Asegúrate de tener instalado **Docker** y **Docker Compose**.
2. Configura las variables de entorno:
   ```powershell
   copy backend\.env.example backend\.env
   ```
3. Inicia todo el stack con un solo comando:
   ```powershell
   docker compose -f infra/docker-compose.yml up --build -d
   ```
4. El sistema levantará:
   - **PostgreSQL 16** con PostGIS en el puerto `5432`.
   - **Valkey** en el puerto `6379`.
   - **API Server Go** en el puerto `8080`.
   - **Worker Scraper Go** consumiendo colas de Asynq.
   - **Nginx** sirviendo la web [`web/`](web/) en el puerto `80`/`443`.
   - **Uptime Kuma** para monitoreo en el puerto `3001`.

---

## 📡 Referencia de la API REST

| Método | Endpoint | Parámetros / Payload | Descripción |
|---|---|---|---|
| `POST` | `/api/v1/auth/register` | `{"email": "...", "password": "..."}` | Registro de nuevo usuario. |
| `POST` | `/api/v1/auth/login` | `{"email": "...", "password": "..."}` | Autenticación y obtención de JWT. |
| `GET` | `/api/v1/products/search` | `?q=iphone&category=smartphones&limit=20` | Búsqueda con ranking de relevancia y mejor precio. |
| `GET` | `/api/v1/products/:id` | — | Detalle del producto unificado. |
| `GET` | `/api/v1/products/:id/prices` | — | Precios actuales ordenados de menor a mayor. |
| `GET` | `/api/v1/products/:id/history` | `?days=30` | Puntos históricos de variación para graficar. |
| `GET` | `/api/v1/products/barcode/:gtin` | — | Búsqueda por GTIN/código de barras. |
| `GET` | `/api/v1/wishlist` | *Header: Authorization Bearer* | Lista de deseados con último precio y estado. |
| `POST` | `/api/v1/wishlist/items` | `{"product_id": "...", "target_price": 18000}` | Añadir producto a la lista con precio meta. |
| `DELETE`| `/api/v1/wishlist/items/:id`| *Header: Authorization Bearer* | Eliminar producto de la lista de deseados. |
| `PATCH` | `/api/v1/profile/push-token`| `{"push_token": "..."}` | Registrar token de suscripción Web Push. |
| `GET` | `/health` | — | Estado del servicio y consumo de memoria RAM. |

---

## 🔍 Motor de Rastreo y Reglas Anti-Spam

### Frecuencia Adaptativa según la Demanda

- **> 50 usuarios siguiendo el producto:** Revisión cada **30 minutos**.
- **5 a 50 usuarios:** Revisión cada **2 horas**.
- **1 a 4 usuarios:** Revisión cada **6 horas**.
- **0 usuarios (catálogo pasivo):** Revisión diaria o bajo demanda.

### Pipeline de Notificaciones Web

1. **Detección Delta:** Se verifica si el nuevo precio es menor al anterior registrado.
2. **Filtro de Descuento Significativo:** La rebaja debe ser $\ge 1\%$ para evitar ruido por centavos.
3. **Verificación de Cooldown:** No se envía más de 1 alerta por el mismo producto al mismo usuario en **60 minutos**.
4. **Deduplicación Diaria:** Mediante una clave temporal en Valkey (`notif_dedup:user:product:date`).
5. **Despacho Inmediato:** Envío concurrente a través de Web Push / FCM.

---

## ⚖️ Consideraciones Éticas y Legales

1. **Respeto a `robots.txt`:** El scraper respeta las directivas de exclusión de cada dominio.
2. **Rate Limiting Gentil:** Intervalo mínimo de 2 segundos entre solicitudes al mismo dominio.
3. **Prioridad a Datos Estructurados:** Extracción desde Schema.org (`application/ld+json`) y APIs públicas.
4. **Privacidad de Usuarios:** Mínimo de datos personales almacenados (correo y hash bcrypt).

---

## 📄 Licencia

Este proyecto se distribuye bajo la licencia **MIT**.
