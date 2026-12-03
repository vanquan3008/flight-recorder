package maintenance

import (
	"errors"
	"math"
)

func batchLimit(size int) (int32, error) {
	if size < 1 || size > math.MaxInt32 {
		return 0, errors.New("retention batch size must be between 1 and 2147483647")
	}
	return int32(size), nil
}
