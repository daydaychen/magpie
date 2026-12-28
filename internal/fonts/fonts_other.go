package fonts

import "errors"

const Available = false

func installed() ([]Face, error) {
	return nil, errors.New("installed fonts are not available in this build")
}
