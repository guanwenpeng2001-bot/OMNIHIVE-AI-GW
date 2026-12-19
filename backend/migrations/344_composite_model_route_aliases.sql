-- Exact routes may publish alternate public spellings. Ordinary route writes
-- already invalidate the catalog generation via the existing group trigger.
ALTER TABLE composite_model_routes ADD COLUMN IF NOT EXISTS aliases JSONB;

-- Serialize edits per group so concurrent creates cannot claim the same name.
CREATE OR REPLACE FUNCTION check_composite_route_aliases() RETURNS trigger AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL OR NOT NEW.enabled OR NEW.match_type <> 'exact' THEN
        RETURN NEW;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('composite-route-names:' || NEW.group_id::text, 0));
    IF EXISTS (
        SELECT 1 FROM composite_model_routes r
        WHERE r.group_id = NEW.group_id AND r.id <> NEW.id AND r.deleted_at IS NULL
          AND r.enabled AND r.match_type = 'exact'
          AND (EXISTS (SELECT 1 FROM jsonb_array_elements_text(NEW.aliases) a(name)
                       WHERE lower(a.name) = lower(r.public_model)
                          OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(r.aliases) b(name)
                                     WHERE lower(b.name) = lower(a.name)))
               OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(r.aliases) a(name)
                          WHERE lower(a.name) = lower(NEW.public_model)))
    ) THEN
        RAISE EXCEPTION 'composite route alias conflict' USING ERRCODE = '23505', CONSTRAINT = 'composite_route_alias_unique';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS guard_composite_route_aliases ON composite_model_routes;
CREATE TRIGGER guard_composite_route_aliases BEFORE INSERT OR UPDATE OF aliases, public_model, group_id, enabled, match_type, deleted_at
ON composite_model_routes FOR EACH ROW EXECUTE FUNCTION check_composite_route_aliases();
