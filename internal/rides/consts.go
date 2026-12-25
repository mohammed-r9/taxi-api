package rides

import "time"

const (
	rideQouteKeyPrefix      = "ride_qoute:user:"  // + user id
	userHasRidePrefix       = "user:active_ride:" // + user id
	rideCandidatesKeyPrefix = "ride:candidates:"  // + ride id
	rideQouteExpiry         = time.Minute * 2
	rideCandidatesExpiry    = time.Minute * 2
	natsRideStream          = "RIDES"
	natsRideDispatch        = "ride.dispatch"
	natsRideConsumer        = "ride-dispatch"
)
