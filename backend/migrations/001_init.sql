-- ============================================================
-- Migración 001: Esquema inicial de PriceHawk
-- Ejecutar: psql -U pricehawk -d pricehawk -f 001_init.sql
-- ============================================================

-- Extensiones necesarias
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "postgis";
CREATE EXTENSION IF NOT EXISTS "pg_trgm";
CREATE EXTENSION IF NOT EXISTS "btree_gist";

-- =====================
-- USUARIOS
-- =====================
CREATE TABLE IF NOT EXISTS users (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    email         VARCHAR(254) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    push_token    TEXT,
    locale        VARCHAR(8) NOT NULL DEFAULT 'es',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_login    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);

-- =====================
-- PRODUCTOS
-- =====================
CREATE TABLE IF NOT EXISTS products (
    id             UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    gtin           VARCHAR(14) UNIQUE,
    name           VARCHAR(500) NOT NULL,
    brand          VARCHAR(200),
    category       VARCHAR(100),
    description    TEXT,
    image_url      TEXT,
    specs          JSONB DEFAULT '{}',
    search_vector  TSVECTOR,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_products_gtin ON products(gtin) WHERE gtin IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_products_search ON products USING GIN(search_vector);
CREATE INDEX IF NOT EXISTS idx_products_trgm ON products USING GIN(name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_products_category ON products(category);
CREATE INDEX IF NOT EXISTS idx_products_brand ON products(brand);

-- Trigger para mantener search_vector actualizado automáticamente
CREATE OR REPLACE FUNCTION products_search_vector_update() RETURNS TRIGGER AS $$
BEGIN
    NEW.search_vector := to_tsvector('spanish',
        COALESCE(NEW.name, '') || ' ' ||
        COALESCE(NEW.brand, '') || ' ' ||
        COALESCE(NEW.description, '') || ' ' ||
        COALESCE(NEW.gtin, '')
    );
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_products_search_vector ON products;
CREATE TRIGGER trg_products_search_vector
    BEFORE INSERT OR UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION products_search_vector_update();

-- =====================
-- ALIASES DE PRODUCTO
-- =====================
CREATE TABLE IF NOT EXISTS product_aliases (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id  UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    store_id    VARCHAR(50) NOT NULL,
    source_sku  VARCHAR(200) NOT NULL,
    source_name TEXT,
    UNIQUE(store_id, source_sku)
);
CREATE INDEX IF NOT EXISTS idx_aliases_product ON product_aliases(product_id);
CREATE INDEX IF NOT EXISTS idx_aliases_store_sku ON product_aliases(store_id, source_sku);

-- =====================
-- TIENDAS
-- =====================
CREATE TABLE IF NOT EXISTS stores (
    id            VARCHAR(50) PRIMARY KEY,
    name          VARCHAR(200) NOT NULL,
    base_url      TEXT NOT NULL,
    logo_url      TEXT,
    scrape_config JSONB DEFAULT '{}',
    is_active     BOOLEAN NOT NULL DEFAULT TRUE
);

-- Tiendas de muestra para el MVP (México)
INSERT INTO stores (id, name, base_url, logo_url, scrape_config) VALUES
    ('mercadolibre_mx', 'MercadoLibre México', 'https://www.mercadolibre.com.mx', NULL,
     '{"type": "api", "api_base": "https://api.mercadolibre.com"}'),
    ('amazon_mx', 'Amazon México', 'https://www.amazon.com.mx', NULL,
     '{"type": "jsonld", "price_selector": "#priceblock_ourprice"}'),
    ('liverpool', 'Liverpool', 'https://www.liverpool.com.mx', NULL,
     '{"type": "jsonld"}'),
    ('walmart_mx', 'Walmart México', 'https://www.walmart.com.mx', NULL,
     '{"type": "jsonld"}'),
    ('home_depot_mx', 'Home Depot México', 'https://www.homedepot.com.mx', NULL,
     '{"type": "jsonld"}')
ON CONFLICT (id) DO NOTHING;

-- =====================
-- SUCURSALES (geoespacial)
-- =====================
CREATE TABLE IF NOT EXISTS store_locations (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    store_id    VARCHAR(50) NOT NULL REFERENCES stores(id),
    branch_name VARCHAR(200) NOT NULL,
    address     TEXT,
    location    GEOMETRY(Point, 4326),
    phone       VARCHAR(30),
    is_active   BOOLEAN NOT NULL DEFAULT TRUE
);
CREATE INDEX IF NOT EXISTS idx_store_locations_geo ON store_locations USING GIST(location);
CREATE INDEX IF NOT EXISTS idx_store_locations_store ON store_locations(store_id);

-- =====================
-- LISTADOS (producto × tienda)
-- =====================
CREATE TABLE IF NOT EXISTS listings (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    store_id     VARCHAR(50) NOT NULL REFERENCES stores(id),
    external_url TEXT,
    external_id  VARCHAR(300),
    in_stock     BOOLEAN NOT NULL DEFAULT TRUE,
    last_checked TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, external_id)
);
CREATE INDEX IF NOT EXISTS idx_listings_product ON listings(product_id);
CREATE INDEX IF NOT EXISTS idx_listings_store ON listings(store_id);
CREATE INDEX IF NOT EXISTS idx_listings_last_checked ON listings(last_checked);

-- =====================
-- HISTORIAL DE PRECIOS (solo cuando cambia)
-- =====================
CREATE TABLE IF NOT EXISTS price_records (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id     UUID NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    price          NUMERIC(12, 2) NOT NULL,
    currency       CHAR(3) NOT NULL DEFAULT 'MXN',
    original_price NUMERIC(12, 2),
    discount_label VARCHAR(50),
    recorded_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    granularity    CHAR(1) NOT NULL DEFAULT 'D'
        CHECK (granularity IN ('D', 'W', 'M'))
);
CREATE INDEX IF NOT EXISTS idx_price_listing_time ON price_records(listing_id, recorded_at DESC);
CREATE INDEX IF NOT EXISTS idx_price_recorded ON price_records(recorded_at);

-- =====================
-- WISHLISTS
-- =====================
CREATE TABLE IF NOT EXISTS wishlists (
    id         UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       VARCHAR(200) NOT NULL DEFAULT 'Mi Lista',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wishlists_user ON wishlists(user_id);

CREATE TABLE IF NOT EXISTS wishlist_items (
    id                   UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    wishlist_id          UUID NOT NULL REFERENCES wishlists(id) ON DELETE CASCADE,
    product_id           UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    target_price         NUMERIC(12, 2),
    notify_any_drop      BOOLEAN NOT NULL DEFAULT TRUE,
    notify_back_in_stock BOOLEAN NOT NULL DEFAULT TRUE,
    added_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(wishlist_id, product_id)
);
CREATE INDEX IF NOT EXISTS idx_wi_wishlist ON wishlist_items(wishlist_id);
CREATE INDEX IF NOT EXISTS idx_wi_product ON wishlist_items(product_id);

-- =====================
-- REGLAS DE ALERTA
-- =====================
CREATE TABLE IF NOT EXISTS alert_rules (
    id               UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    wishlist_item_id UUID NOT NULL REFERENCES wishlist_items(id) ON DELETE CASCADE,
    trigger_type     VARCHAR(30) NOT NULL
        CHECK (trigger_type IN ('price_drop', 'target_price', 'back_in_stock', 'flash_sale')),
    threshold_value  NUMERIC(12, 2),
    last_triggered   TIMESTAMPTZ,
    cooldown_minutes INT NOT NULL DEFAULT 60,
    is_active        BOOLEAN NOT NULL DEFAULT TRUE
);
CREATE INDEX IF NOT EXISTS idx_alert_item ON alert_rules(wishlist_item_id);
CREATE INDEX IF NOT EXISTS idx_alert_active ON alert_rules(is_active) WHERE is_active = TRUE;

-- =====================
-- LOG DE NOTIFICACIONES
-- =====================
CREATE TABLE IF NOT EXISTS notification_log (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id  UUID NOT NULL REFERENCES products(id),
    type        VARCHAR(30) NOT NULL,
    old_price   NUMERIC(12, 2),
    new_price   NUMERIC(12, 2),
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered   BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS idx_notiflog_user ON notification_log(user_id, sent_at DESC);

-- =====================
-- VISTAS
-- =====================

-- Precio actual de cada listing (el más reciente)
CREATE OR REPLACE VIEW v_current_prices AS
SELECT DISTINCT ON (listing_id)
    l.id AS listing_id,
    l.product_id,
    l.store_id,
    l.in_stock,
    pr.price,
    pr.currency,
    pr.original_price,
    pr.discount_label,
    pr.recorded_at
FROM listings l
JOIN price_records pr ON pr.listing_id = l.id
ORDER BY listing_id, pr.recorded_at DESC;

-- =====================
-- FUNCIÓN DE COMPACTACIÓN
-- =====================
CREATE OR REPLACE FUNCTION compact_price_history() RETURNS void AS $$
DECLARE
    deleted_weekly INT;
    deleted_monthly INT;
BEGIN
    -- Compactar a mensual: registros > 365 días
    WITH to_keep AS (
        SELECT DISTINCT ON (listing_id, DATE_TRUNC('month', recorded_at)) id
        FROM price_records
        WHERE recorded_at < NOW() - INTERVAL '365 days'
        ORDER BY listing_id, DATE_TRUNC('month', recorded_at), recorded_at DESC
    )
    DELETE FROM price_records
    WHERE recorded_at < NOW() - INTERVAL '365 days'
      AND id NOT IN (SELECT id FROM to_keep);

    GET DIAGNOSTICS deleted_monthly = ROW_COUNT;

    UPDATE price_records SET granularity = 'M'
    WHERE recorded_at < NOW() - INTERVAL '365 days' AND granularity != 'M';

    -- Compactar a semanal: registros 90–365 días
    WITH to_keep AS (
        SELECT DISTINCT ON (listing_id, DATE_TRUNC('week', recorded_at)) id
        FROM price_records
        WHERE recorded_at BETWEEN NOW() - INTERVAL '365 days' AND NOW() - INTERVAL '90 days'
          AND granularity = 'D'
        ORDER BY listing_id, DATE_TRUNC('week', recorded_at), recorded_at DESC
    )
    DELETE FROM price_records
    WHERE recorded_at BETWEEN NOW() - INTERVAL '365 days' AND NOW() - INTERVAL '90 days'
      AND granularity = 'D'
      AND id NOT IN (SELECT id FROM to_keep);

    GET DIAGNOSTICS deleted_weekly = ROW_COUNT;

    UPDATE price_records SET granularity = 'W'
    WHERE recorded_at BETWEEN NOW() - INTERVAL '365 days' AND NOW() - INTERVAL '90 days'
      AND granularity = 'D';

    RAISE NOTICE 'Compactación completada: % registros semanales eliminados, % mensuales eliminados',
        deleted_weekly, deleted_monthly;
END;
$$ LANGUAGE plpgsql;

-- =====================
-- DATOS DE PRUEBA (solo para desarrollo)
-- =====================
-- Para insertar datos de prueba, ejecutar: psql ... -f 001_init.sql -v seed=true
-- Solo insertamos si existe la variable de sesión:
DO $$
BEGIN
    IF current_setting('app.seed', true) = 'true' THEN
        -- Producto de ejemplo
        INSERT INTO products (id, gtin, name, brand, category, description, image_url) VALUES
            ('550e8400-e29b-41d4-a716-446655440001', '0194253716099',
             'Apple iPhone 15 Pro 256GB Natural Titanium', 'Apple', 'smartphones',
             'El iPhone 15 Pro con chip A17 Pro y cámara de 48 MP.',
             'https://store.storeimages.cdn-apple.com/iphone15pro.jpg'),
            ('550e8400-e29b-41d4-a716-446655440002', '0194503921022',
             'Samsung Galaxy S24 Ultra 256GB Titanium Black', 'Samsung', 'smartphones',
             'El Galaxy S24 Ultra con S Pen integrado y cámara de 200 MP.',
             'https://images.samsung.com/galaxy-s24-ultra.jpg')
        ON CONFLICT DO NOTHING;

        -- Listings de ejemplo
        INSERT INTO listings (id, product_id, store_id, external_url, external_id, in_stock) VALUES
            ('660e8400-e29b-41d4-a716-446655440001',
             '550e8400-e29b-41d4-a716-446655440001',
             'amazon_mx',
             'https://www.amazon.com.mx/dp/B0C6TXHSV4',
             'B0C6TXHSV4', true),
            ('660e8400-e29b-41d4-a716-446655440002',
             '550e8400-e29b-41d4-a716-446655440001',
             'mercadolibre_mx',
             'https://www.mercadolibre.com.mx/MLM-123456789',
             'MLM123456789', true)
        ON CONFLICT DO NOTHING;

        -- Precios históricos de ejemplo
        INSERT INTO price_records (listing_id, price, currency, original_price, recorded_at) VALUES
            ('660e8400-e29b-41d4-a716-446655440001', 21499.00, 'MXN', NULL, NOW() - INTERVAL '30 days'),
            ('660e8400-e29b-41d4-a716-446655440001', 19999.00, 'MXN', 21499.00, NOW() - INTERVAL '15 days'),
            ('660e8400-e29b-41d4-a716-446655440001', 18999.00, 'MXN', 21499.00, NOW() - INTERVAL '2 days'),
            ('660e8400-e29b-41d4-a716-446655440002', 20500.00, 'MXN', NULL, NOW() - INTERVAL '25 days'),
            ('660e8400-e29b-41d4-a716-446655440002', 18750.00, 'MXN', 20500.00, NOW() - INTERVAL '5 days')
        ON CONFLICT DO NOTHING;

        RAISE NOTICE 'Datos de seed insertados';
    END IF;
END $$;

