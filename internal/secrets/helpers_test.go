package secrets

import dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"

func putParams(ref string, ct []byte) dbgen.PutSecretParams {
	return dbgen.PutSecretParams{Ref: ref, Ciphertext: ct, Now: 1}
}
