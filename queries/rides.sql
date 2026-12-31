-- name: CreateRide :one
INSERT INTO rides (
	customer_id,
	origin,
	destination,
	fare,
	estimated_time_of_arrival
) VALUES (
	@customer_id,
	ST_SetSRID(ST_MakePoint(@origin_longitude::double precision, @origin_latitude::double precision), 4326)::geography,
	ST_SetSRID(ST_MakePoint(@destination_longitude::double precision, @destination_latitude::double precision), 4326)::geography,
	COALESCE(@fare::double precision, 0),
	COALESCE(@estimated_time_of_arrival::timestamptz, CURRENT_TIMESTAMP)
)
RETURNING id;

-- name: AssignRideDriver :execrows
UPDATE rides
SET driver_id    = @driver_id,
    status       = 'driver_assigned',
    accepted_at  = CURRENT_TIMESTAMP
WHERE id = @ride_id
  AND status = 'requested'
  AND driver_id IS NULL
  AND deleted_at IS NULL;

-- name: GetRide :one
SELECT id,
       customer_id,
       driver_id,
       status::text AS status,
       ST_Y(origin::geometry)::double precision AS origin_latitude,
       ST_X(origin::geometry)::double precision AS origin_longitude,
       ST_Y(destination::geometry)::double precision AS destination_latitude,
       ST_X(destination::geometry)::double precision AS destination_longitude
FROM rides
WHERE id = @id
  AND deleted_at IS NULL;

-- name: MarkRideNoDrivers :execrows
UPDATE rides
SET status = 'no_drivers'
WHERE id = @id
  AND status = 'requested'
  AND driver_id IS NULL
  AND deleted_at IS NULL;

-- name: CompleteRide :execrows
UPDATE rides
SET status       = 'completed',
    completed_at = CURRENT_TIMESTAMP
WHERE id = @id
  AND driver_id = @driver_id
  AND status IN ('driver_assigned', 'driver_arrived', 'in_progress')
  AND deleted_at IS NULL;

-- name: CancelRide :execrows
UPDATE rides
SET status              = 'cancelled',
    cancelled_at        = CURRENT_TIMESTAMP,
    cancelled_by        = @cancelled_by,
    cancellation_reason = @cancellation_reason
WHERE id = @id
  AND status IN ('requested', 'driver_assigned', 'driver_arrived', 'in_progress')
  AND deleted_at IS NULL;
