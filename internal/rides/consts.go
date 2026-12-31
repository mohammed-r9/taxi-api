package rides

import "time"

const (
	rideQouteKeyPrefix      = "ride_qoute:user:"  // + user id
	userHasRidePrefix       = "user:active_ride:" // + user id
	rideCandidatesKeyPrefix = "ride:candidates:"  // + ride id
	rideSearchKeyPrefix     = "ride:search:"      // + ride id
	rideLockKeyPrefix       = "ride:lock:"        // + ride id
	rideQouteExpiry         = time.Minute * 2
	rideCandidatesExpiry    = time.Minute * 2
	rideSearchExpiry        = time.Minute * 2
	rideLockExpiry          = 15 * time.Second
	natsRideStream          = "RIDES"
	natsRideDispatch        = "ride.dispatch"
	natsRideExpand          = "ride.dispatch.expand"
	natsRideConsumer        = "ride-dispatch"
	natsRideExpandConsumer  = "ride-expand"
)
