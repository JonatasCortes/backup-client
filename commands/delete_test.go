package commands

// fakeSnapshotDeleter: guarda calls, gotContext, gotID e devolve err.
type fakeSnapshotDeleter struct{ ... }
func (f *fakeSnapshotDeleter) DeleteSnapshot(ctx context.Context, id string) error

func TestDeleteRemovesTheSnapshotAndConfirms(t *testing.T)
//   "--snapshot snap_1" | "--snapshot=snap_2"

func TestDeleteRejectsInvalidOptionsWithoutCallingTheServer(t *testing.T)
//   opção ausente | opção vazia | opção desconhecida | argumento solto | --help (flag.ErrHelp)

func TestDeleteNeverRepeatsALooseArgument(t *testing.T)
//   erro não contém "extra"

func TestDeleteTranslatesTheErrorsOfTheServer(t *testing.T)
//   404 | 400 | 401 | 500 | ConnectError | resposta fora do protocolo | context.Canceled
//   stdout sempre vazio em caso de erro