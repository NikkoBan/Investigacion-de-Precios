// demo/server.js — Servidor interactivo ejecutable del MVP de PriceHawk
// Corre sobre Node.js nativo (sin dependencias externas).
// Implementa la API REST diseñada, simulación de rastreo en tiempo real y UI web completa.

const http = require('http');
const fs = require('fs');
const path = require('path');
const url = require('url');
const crypto = require('crypto');

const PORT = process.env.PORT || 8080;

// ─── BASE DE DATOS EN MEMORIA (Esquema PriceHawk) ───────────────────────────
const db = {
  products: [
    {
      id: "prod-001",
      gtin: "0194253716099",
      name: "Apple iPhone 15 Pro 256GB Natural Titanium",
      brand: "Apple",
      category: "smartphones",
      description: "Smartphone con chip A17 Pro, diseño en titanio aeroespacial y cámara Pro de 48 MP.",
      image_url: "https://images.unsplash.com/photo-1695048133142-1a20484d2569?w=400&q=80",
      created_at: new Date(Date.now() - 30 * 86400000).toISOString()
    },
    {
      id: "prod-002",
      gtin: "0194503921022",
      name: "Samsung Galaxy S24 Ultra 256GB Titanium Black",
      brand: "Samsung",
      category: "smartphones",
      description: "Galaxy AI integrado, marco de titanio, cámara de 200 MP y pantalla AMOLED 120Hz.",
      image_url: "https://images.unsplash.com/photo-1610945415295-d9bbf067e59c?w=400&q=80",
      created_at: new Date(Date.now() - 25 * 86400000).toISOString()
    },
    {
      id: "prod-003",
      gtin: "0885911478201",
      name: "Taladro Rotomartillo Inalámbrico DeWalt 20V MAX XR",
      brand: "DeWalt",
      category: "herramientas",
      description: "Motor sin escobillas brushless de alto rendimiento, mandril metálico de 1/2 pulgada.",
      image_url: "https://images.unsplash.com/photo-1504148455328-c376907d081c?w=400&q=80",
      created_at: new Date(Date.now() - 40 * 86400000).toISOString()
    },
    {
      id: "prod-004",
      gtin: "0711719541028",
      name: "Consola PlayStation 5 Slim 1TB Digital Edition",
      brand: "Sony",
      category: "videojuegos",
      description: "Velocidad ultrarrápida con SSD personalizado, audio 3D y gatillos adaptativos DualSense.",
      image_url: "https://images.unsplash.com/photo-1606813907291-d86efa9b94db?w=400&q=80",
      created_at: new Date(Date.now() - 15 * 86400000).toISOString()
    },
    {
      id: "prod-005",
      gtin: "0071924145021",
      name: "Aceite Sintético Motor Mobil 1 Advanced 5W-30 (Garrafa 5L)",
      brand: "Mobil 1",
      category: "autos",
      description: "Protección avanzada contra el desgaste, fórmula completamente sintética para alto kilometraje.",
      image_url: "https://images.unsplash.com/photo-1486006920555-c77dce18193b?w=400&q=80",
      created_at: new Date(Date.now() - 20 * 86400000).toISOString()
    }
  ],

  listings: [
    // iPhone 15 Pro
    { id: "list-101", product_id: "prod-001", store_id: "amazon_mx", store_name: "Amazon México", external_url: "https://www.amazon.com.mx", in_stock: true, price: 18499.00, currency: "MXN", original_price: 21999.00 },
    { id: "list-102", product_id: "prod-001", store_id: "mercadolibre_mx", store_name: "MercadoLibre", external_url: "https://www.mercadolibre.com.mx", in_stock: true, price: 18999.00, currency: "MXN", original_price: 20999.00 },
    { id: "list-103", product_id: "prod-001", store_id: "liverpool", store_name: "Liverpool", external_url: "https://www.liverpool.com.mx", in_stock: true, price: 20499.00, currency: "MXN", original_price: 22499.00 },

    // Samsung S24 Ultra
    { id: "list-201", product_id: "prod-002", store_id: "amazon_mx", store_name: "Amazon México", external_url: "https://www.amazon.com.mx", in_stock: true, price: 19990.00, currency: "MXN", original_price: 23999.00 },
    { id: "list-202", product_id: "prod-002", store_id: "mercadolibre_mx", store_name: "MercadoLibre", external_url: "https://www.mercadolibre.com.mx", in_stock: true, price: 19450.00, currency: "MXN", original_price: 22500.00 },
    { id: "list-203", product_id: "prod-002", store_id: "walmart_mx", store_name: "Walmart", external_url: "https://www.walmart.com.mx", in_stock: false, price: 21200.00, currency: "MXN", original_price: 23500.00 },

    // DeWalt
    { id: "list-301", product_id: "prod-003", store_id: "amazon_mx", store_name: "Amazon México", external_url: "https://www.amazon.com.mx", in_stock: true, price: 3199.00, currency: "MXN", original_price: 3899.00 },
    { id: "list-302", product_id: "prod-003", store_id: "home_depot_mx", store_name: "The Home Depot", external_url: "https://www.homedepot.com.mx", in_stock: true, price: 3450.00, currency: "MXN", original_price: 3999.00 },

    // PS5
    { id: "list-401", product_id: "prod-004", store_id: "amazon_mx", store_name: "Amazon México", external_url: "https://www.amazon.com.mx", in_stock: true, price: 8299.00, currency: "MXN", original_price: 9999.00 },
    { id: "list-402", product_id: "prod-004", store_id: "mercadolibre_mx", store_name: "MercadoLibre", external_url: "https://www.mercadolibre.com.mx", in_stock: true, price: 8150.00, currency: "MXN", original_price: 9499.00 },

    // Mobil 1
    { id: "list-501", product_id: "prod-005", store_id: "mercadolibre_mx", store_name: "MercadoLibre", external_url: "https://www.mercadolibre.com.mx", in_stock: true, price: 950.00, currency: "MXN", original_price: 1150.00 },
    { id: "list-502", product_id: "prod-005", store_id: "walmart_mx", store_name: "Walmart", external_url: "https://www.walmart.com.mx", in_stock: true, price: 990.00, currency: "MXN", original_price: 1100.00 }
  ],

  // Historial de precios (solo cuando cambia el valor)
  price_records: [
    { listing_id: "list-101", price: 21999.00, recorded_at: new Date(Date.now() - 30 * 86400000).toISOString() },
    { listing_id: "list-101", price: 20499.00, recorded_at: new Date(Date.now() - 18 * 86400000).toISOString() },
    { listing_id: "list-101", price: 19200.00, recorded_at: new Date(Date.now() - 7 * 86400000).toISOString() },
    { listing_id: "list-101", price: 18499.00, recorded_at: new Date(Date.now() - 1 * 86400000).toISOString() },

    { listing_id: "list-102", price: 20999.00, recorded_at: new Date(Date.now() - 25 * 86400000).toISOString() },
    { listing_id: "list-102", price: 19800.00, recorded_at: new Date(Date.now() - 12 * 86400000).toISOString() },
    { listing_id: "list-102", price: 18999.00, recorded_at: new Date(Date.now() - 3 * 86400000).toISOString() },

    { listing_id: "list-401", price: 9999.00, recorded_at: new Date(Date.now() - 20 * 86400000).toISOString() },
    { listing_id: "list-401", price: 8999.00, recorded_at: new Date(Date.now() - 10 * 86400000).toISOString() },
    { listing_id: "list-401", price: 8299.00, recorded_at: new Date(Date.now() - 2 * 86400000).toISOString() }
  ],

  // Wishlist de usuario demo
  wishlist: [
    {
      id: "w-01",
      product_id: "prod-001",
      target_price: 18000.00,
      notify_any_drop: true,
      notify_back_in_stock: true,
      added_at: new Date(Date.now() - 5 * 86400000).toISOString()
    },
    {
      id: "w-02",
      product_id: "prod-004",
      target_price: 8000.00,
      notify_any_drop: true,
      notify_back_in_stock: true,
      added_at: new Date(Date.now() - 2 * 86400000).toISOString()
    }
  ],

  notifications: [
    {
      id: "notif-1",
      type: "price_drop",
      product_id: "prod-001",
      product_name: "Apple iPhone 15 Pro 256GB Natural Titanium",
      old_price: 19200.00,
      new_price: 18499.00,
      sent_at: new Date(Date.now() - 86400000).toISOString()
    }
  ]
};

// ─── MOTOR DE RASTREO / SIMULADOR DE CAMBIO DE PRECIOS ──────────────────────
function simulatePriceCheck() {
  // Cada 20 segundos simula una fluctuación aleatoria en algún listing
  const randomListing = db.listings[Math.floor(Math.random() * db.listings.length)];
  const product = db.products.find(p => p.id === randomListing.product_id);
  
  // Variación pequeña de precio (-3% a +1%)
  const changeFactor = 1 + (Math.random() * 0.04 - 0.03);
  const oldPrice = randomListing.price;
  const newPrice = Math.round(oldPrice * changeFactor);

  if (newPrice !== oldPrice) {
    randomListing.price = newPrice;
    
    // Guardar en historial SOLO si cambió
    db.price_records.push({
      listing_id: randomListing.id,
      price: newPrice,
      recorded_at: new Date().toISOString()
    });

    console.log(`[PriceHawk Tracker] Cambio detectado: ${product.name} en ${randomListing.store_name} -> $${newPrice} MXN (antes $${oldPrice})`);

    // Evaluar reglas de alerta para usuarios que lo tengan en wishlist
    const wishItem = db.wishlist.find(w => w.product_id === product.id);
    if (wishItem) {
      if (newPrice < oldPrice) {
        const notif = {
          id: "notif-" + Date.now(),
          type: "price_drop",
          product_id: product.id,
          product_name: product.name,
          store_name: randomListing.store_name,
          old_price: oldPrice,
          new_price: newPrice,
          sent_at: new Date().toISOString()
        };
        db.notifications.unshift(notif);
        console.log(`🔔 [PUSH NOTIFICATION] ¡Bajó de precio! ${product.name} bajó a $${newPrice} en ${randomListing.store_name}`);
      }
      if (wishItem.target_price && newPrice <= wishItem.target_price) {
        const targetNotif = {
          id: "notif-target-" + Date.now(),
          type: "target_reached",
          product_id: product.id,
          product_name: product.name,
          store_name: randomListing.store_name,
          old_price: oldPrice,
          new_price: newPrice,
          sent_at: new Date().toISOString()
        };
        db.notifications.unshift(targetNotif);
        console.log(`🎯 [PUSH TARGET] ¡Meta alcanzada! ${product.name} alcanzó tu precio objetivo ($${newPrice} <= $${wishItem.target_price})`);
      }
    }
  }
}

// Iniciar scheduler de rastreo
setInterval(simulatePriceCheck, 15000);

// ─── HELPERS HTTP ────────────────────────────────────────────────────────────
function jsonResponse(res, status, data) {
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Access-Control-Allow-Origin': '*',
    'Access-Control-Allow-Methods': 'GET, POST, PATCH, DELETE, OPTIONS',
    'Access-Control-Allow-Headers': 'Content-Type, Authorization'
  });
  res.end(JSON.stringify(data));
}

function parseBody(req) {
  return new Promise((resolve, reject) => {
    let body = '';
    req.on('data', chunk => body += chunk);
    req.on('end', () => {
      try {
        resolve(body ? JSON.parse(body) : {});
      } catch (e) {
        reject(e);
      }
    });
  });
}

// ─── SERVIDOR HTTP ───────────────────────────────────────────────────────────
const server = http.createServer(async (req, res) => {
  const parsedUrl = url.parse(req.url, true);
  const pathname = parsedUrl.pathname;
  const method = req.method;

  // Manejo de CORS pre-flight
  if (method === 'OPTIONS') {
    res.writeHead(204, {
      'Access-Control-Allow-Origin': '*',
      'Access-Control-Allow-Methods': 'GET, POST, PATCH, DELETE, OPTIONS',
      'Access-Control-Allow-Headers': 'Content-Type, Authorization'
    });
    return res.end();
  }

  // ─── HEALTH CHECK ─────────────────────────────────────────
  if (pathname === '/health') {
    return jsonResponse(res, 200, {
      status: 'ok',
      service: 'PriceHawk MVP Server',
      memory_usage_mb: Math.round(process.memoryUsage().rss / 1024 / 1024),
      uptime_seconds: Math.round(process.uptime()),
      tracked_products: db.products.length,
      tracked_listings: db.listings.length
    });
  }

  // ─── API REST V1 ──────────────────────────────────────────

  // GET /api/v1/products/search?q=...&category=...
  if (pathname === '/api/v1/products/search' && method === 'GET') {
    const q = (parsedUrl.query.q || '').toLowerCase().trim();
    const category = (parsedUrl.query.category || '').toLowerCase().trim();

    let matches = db.products.filter(p => {
      const matchQ = !q || p.name.toLowerCase().includes(q) ||
        p.brand.toLowerCase().includes(q) ||
        (p.gtin && p.gtin.includes(q)) ||
        p.description.toLowerCase().includes(q);
      const matchCat = !category || p.category.toLowerCase() === category;
      return matchQ && matchCat;
    });

    // Enriquecer con mejor precio actual
    const enriched = matches.map(p => {
      const prodListings = db.listings.filter(l => l.product_id === p.id && l.in_stock);
      prodListings.sort((a, b) => a.price - b.price);
      const best = prodListings[0];
      const watchers = db.wishlist.filter(w => w.product_id === p.id).length;

      return {
        ...p,
        best_price: best ? best.price : null,
        best_currency: best ? best.currency : 'MXN',
        best_store: best ? best.store_name : null,
        in_stock: prodListings.length > 0,
        price_drop_pct: best && best.original_price ? Math.round(((best.price - best.original_price) / best.original_price) * 100) : null,
        tracked_by: watchers
      };
    });

    return jsonResponse(res, 200, {
      data: enriched,
      meta: { count: enriched.length, has_more: false }
    });
  }

  // GET /api/v1/products/barcode/:gtin
  if (pathname.startsWith('/api/v1/products/barcode/') && method === 'GET') {
    const gtin = pathname.replace('/api/v1/products/barcode/', '');
    const product = db.products.find(p => p.gtin === gtin);
    if (!product) return jsonResponse(res, 404, { error: 'Producto no encontrado por código de barras' });
    return jsonResponse(res, 200, { data: product });
  }

  // GET /api/v1/products/:id/prices
  if (pathname.match(/^\/api\/v1\/products\/[^/]+\/prices$/) && method === 'GET') {
    const id = pathname.split('/')[4];
    const prices = db.listings
      .filter(l => l.product_id === id)
      .sort((a, b) => a.price - b.price);
    return jsonResponse(res, 200, { product_id: id, prices, count: prices.length });
  }

  // GET /api/v1/products/:id/history
  if (pathname.match(/^\/api\/v1\/products\/[^/]+\/history$/) && method === 'GET') {
    const id = pathname.split('/')[4];
    const prodListings = db.listings.filter(l => l.product_id === id);
    const listingIds = prodListings.map(l => l.id);
    const history = db.price_records.filter(r => listingIds.includes(r.listing_id));
    return jsonResponse(res, 200, { product_id: id, history, count: history.length });
  }

  // GET /api/v1/products/:id
  if (pathname.match(/^\/api\/v1\/products\/[^/]+$/) && method === 'GET') {
    const id = pathname.split('/')[4];
    const product = db.products.find(p => p.id === id);
    if (!product) return jsonResponse(res, 404, { error: 'Producto no encontrado' });
    return jsonResponse(res, 200, { data: product });
  }

  // GET /api/v1/wishlist
  if (pathname === '/api/v1/wishlist' && method === 'GET') {
    const items = db.wishlist.map(w => {
      const product = db.products.find(p => p.id === w.product_id);
      const prodListings = db.listings.filter(l => l.product_id === w.product_id && l.in_stock);
      prodListings.sort((a, b) => a.price - b.price);
      const best = prodListings[0];

      return {
        id: w.id,
        product_id: w.product_id,
        product_name: product ? product.name : 'Desconocido',
        product_image_url: product ? product.image_url : null,
        product_brand: product ? product.brand : null,
        target_price: w.target_price,
        notify_any_drop: w.notify_any_drop,
        notify_back_in_stock: w.notify_back_in_stock,
        added_at: w.added_at,
        current_best_price: best ? best.price : null,
        current_best_currency: best ? best.currency : 'MXN',
        current_best_store: best ? best.store_name : null,
        in_stock: prodListings.length > 0
      };
    });
    return jsonResponse(res, 200, { data: items, count: items.length });
  }

  // POST /api/v1/wishlist/items
  if (pathname === '/api/v1/wishlist/items' && method === 'POST') {
    try {
      const body = await parseBody(req);
      const existing = db.wishlist.find(w => w.product_id === body.product_id);
      if (existing) {
        existing.target_price = body.target_price !== undefined ? body.target_price : existing.target_price;
        return jsonResponse(res, 200, { data: existing });
      }
      const newItem = {
        id: "w-" + Date.now(),
        product_id: body.product_id,
        target_price: body.target_price ? Number(body.target_price) : null,
        notify_any_drop: body.notify_any_drop !== false,
        notify_back_in_stock: body.notify_back_in_stock !== false,
        added_at: new Date().toISOString()
      };
      db.wishlist.push(newItem);
      return jsonResponse(res, 201, { data: newItem });
    } catch (e) {
      return jsonResponse(res, 400, { error: 'Payload inválido' });
    }
  }

  // DELETE /api/v1/wishlist/items/:id
  if (pathname.match(/^\/api\/v1\/wishlist\/items\/[^/]+$/) && method === 'DELETE') {
    const id = pathname.split('/')[5];
    const idx = db.wishlist.findIndex(w => w.id === id || w.product_id === id);
    if (idx !== -1) {
      db.wishlist.splice(idx, 1);
      res.writeHead(204);
      return res.end();
    }
    return jsonResponse(res, 404, { error: 'Item no encontrado' });
  }

  // GET /api/v1/profile/notifications
  if (pathname === '/api/v1/profile/notifications' && method === 'GET') {
    return jsonResponse(res, 200, { data: db.notifications, count: db.notifications.length });
  }

  // ─── WEB APP INTERACTIVA (PWA desde web/) ──────────────────
  const webDir = path.join(__dirname, '..', 'web');
  const staticFiles = {
    '/': { file: 'index.html', type: 'text/html; charset=utf-8' },
    '/index.html': { file: 'index.html', type: 'text/html; charset=utf-8' },
    '/manifest.webmanifest': { file: 'manifest.webmanifest', type: 'application/manifest+json; charset=utf-8' },
    '/sw.js': { file: 'sw.js', type: 'application/javascript; charset=utf-8' }
  };

  if (staticFiles[pathname] && method === 'GET') {
    const entry = staticFiles[pathname];
    const filePath = path.join(webDir, entry.file);
    try {
      const content = fs.readFileSync(filePath);
      res.writeHead(200, { 'Content-Type': entry.type });
      return res.end(content);
    } catch (err) {
      return jsonResponse(res, 500, { error: 'No se pudo cargar el archivo web' });
    }
  }

  // 404 Not Found
  return jsonResponse(res, 404, { error: 'Endpoint no encontrado' });
});

// Iniciar servidor
server.listen(PORT, '0.0.0.0', () => {
  console.log(`=======================================================`);
  console.log(`🚀 PriceHawk Web MVP Server iniciado con éxito`);
  console.log(`🌐 Acceso Web: http://localhost:${PORT}`);
  console.log(`📡 API Health: http://localhost:${PORT}/health`);
  console.log(`🔍 Búsqueda:   http://localhost:${PORT}/api/v1/products/search?q=iphone`);
  console.log(`🦅 Motor de rastreo activo (simulación cada 15s)`);
  console.log(`=======================================================`);
});
