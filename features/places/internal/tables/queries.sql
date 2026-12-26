-- name: AddPlace :exec
INSERT OR REPLACE INTO places_made (place, community, kind, name) VALUES (@place, @community, @kind, @name);

-- name: PlacesWithin :many
SELECT * FROM places_made WHERE community = '' OR community = @community ORDER BY name, place;

-- name: ForgetPlace :exec
DELETE FROM places_made WHERE place = @place;

-- name: MovePlace :exec
UPDATE places_made SET community = @community WHERE place = @place AND community <> '';
