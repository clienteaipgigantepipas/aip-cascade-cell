package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"aipcell/captura/internal/domain"
	"aipcell/captura/migrations"
)

// Each test gets a fresh database in the Postgres of TEST_DATABASE_URL
// (start one with scripts/test-db.ps1). Without it the tests are skipped,
// and the Makefile/CI target fails if any were skipped.

func bancoNovo(t *testing.T) string {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL nao definida (rode scripts/test-db.ps1)")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("conectar no Postgres de teste: %v", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	nome := "aipcell_teste_" + hex.EncodeToString(b)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+nome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP DATABASE IF EXISTS "+nome+" WITH (FORCE)")
		_ = conn.Close(context.Background())
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + nome
	return u.String()
}

func conectar(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	cfg, err := ConfigConexao(dsn)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func bancoMigrado(t *testing.T) *pgx.Conn {
	t.Helper()
	conn := conectar(t, bancoNovo(t))
	if _, err := Aplicar(context.Background(), conn, migrations.FS); err != nil {
		t.Fatalf("aplicar migrations: %v", err)
	}
	return conn
}

func codigoSQL(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

const (
	sqlInserirCaptura = `INSERT INTO capturas (request_id, user_id, categoria, tipo, payload, foto_principal_url)
		VALUES ($1, gen_random_uuid(), $2, $3, '{}'::jsonb, 'https://fotos.aipcell.test/a.jpg') RETURNING id`
	requestIDTeste = "3f1c9a52-7b4e-4c1d-9a8e-2b6f0d4e8a11"
)

func TestLerMigrations_ChecksumIgnoraFimDeLinhaDoWindows(t *testing.T) {
	// Arrange
	lf := fstest.MapFS{"001_a.sql": {Data: []byte("SELECT 1;\nSELECT 2;\n")}}
	crlf := fstest.MapFS{"001_a.sql": {Data: []byte("SELECT 1;\r\nSELECT 2;\r\n")}}

	// Act
	a, errA := LerMigrations(lf)
	b, errB := LerMigrations(crlf)

	// Assert
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a[0].Checksum != b[0].Checksum {
		t.Error("CRLF e LF deveriam ter o mesmo checksum")
	}
}

func TestLerMigrations_RejeitaNomeForaDoPadrao(t *testing.T) {
	// Arrange
	fsys := fstest.MapFS{"criar tabela.sql": {Data: []byte("SELECT 1;")}}

	// Act
	_, err := LerMigrations(fsys)

	// Assert
	if err == nil {
		t.Fatal("deveria rejeitar nome fora do padrao NNN_nome.sql")
	}
}

func TestLerMigrations_OrdenaEIgnoraOutrosArquivos(t *testing.T) {
	// Arrange / Act
	ms, err := LerMigrations(migrations.FS)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var versoes []string
	for _, m := range ms {
		versoes = append(versoes, m.Versao)
	}
	esperado := []string{
		"001_create_capturas", "002_create_outbox_events", "003_create_audit_log",
		"004_create_sheet_tabs", "005_create_google_sheet_config", "006_create_sheet_write_leases",
		"007_add_capturas_captured_at",
	}
	if !slices.Equal(versoes, esperado) {
		t.Errorf("versoes: %v", versoes)
	}
}

func TestAplicar_BancoVazioRecebeTodasESegundaVezNada(t *testing.T) {
	// Arrange
	conn := conectar(t, bancoNovo(t))
	ctx := context.Background()

	// Act
	primeira, err1 := Aplicar(ctx, conn, migrations.FS)
	segunda, err2 := Aplicar(ctx, conn, migrations.FS)

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if len(primeira) != totalMigrations {
		t.Errorf("primeira execucao aplicou %v", primeira)
	}
	if len(segunda) != 0 {
		t.Errorf("segunda execucao deveria ser vazia, aplicou %v", segunda)
	}
}

func TestAplicar_MigrationAlteradaDepoisDeAplicadaFalha(t *testing.T) {
	// Arrange
	conn := conectar(t, bancoNovo(t))
	ctx := context.Background()
	original := fstest.MapFS{"001_x.sql": {Data: []byte("CREATE TABLE x (id INT);")}}
	alterada := fstest.MapFS{"001_x.sql": {Data: []byte("CREATE TABLE x (id BIGINT);")}}
	if _, err := Aplicar(ctx, conn, original); err != nil {
		t.Fatal(err)
	}

	// Act
	_, err := Aplicar(ctx, conn, alterada)

	// Assert
	if !errors.Is(err, ErrChecksumDivergente) {
		t.Fatalf("esperado ErrChecksumDivergente, obtido %v", err)
	}
}

func TestAplicar_MigrationComErroNaoFicaRegistrada(t *testing.T) {
	// Arrange
	conn := conectar(t, bancoNovo(t))
	ctx := context.Background()
	quebrada := fstest.MapFS{"001_x.sql": {Data: []byte("CREATE TABLE x (id INT); SELECT * FROM nao_existe;")}}

	// Act
	_, err := Aplicar(ctx, conn, quebrada)

	// Assert
	if err == nil {
		t.Fatal("deveria falhar")
	}
	var n int
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n)
	var existe bool
	_ = conn.QueryRow(ctx, `SELECT to_regclass('x') IS NOT NULL`).Scan(&existe)
	if n != 0 || existe {
		t.Errorf("rollback incompleto: registradas=%d, tabela x existe=%v", n, existe)
	}
}

func TestAplicar_DoisMigradoresAoMesmoTempoAplicamUmaVez(t *testing.T) {
	// Arrange
	dsn := bancoNovo(t)
	conns := []*pgx.Conn{conectar(t, dsn), conectar(t, dsn), conectar(t, dsn)}
	ctx := context.Background()
	resultados := make([][]string, len(conns))
	erros := make([]error, len(conns))

	// Act
	var wg sync.WaitGroup
	for i, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resultados[i], erros[i] = Aplicar(ctx, c, migrations.FS)
		}()
	}
	wg.Wait()

	// Assert
	total := 0
	for i := range conns {
		if erros[i] != nil {
			t.Errorf("migrador %d: %v", i, erros[i])
		}
		total += len(resultados[i])
	}
	if total != totalMigrations {
		t.Errorf("as %d migrations deveriam ser aplicadas uma unica vez no total, foram %d", totalMigrations, total)
	}
}

func TestCapturas_RequestIDDuplicadoViolaUnique(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	var id string
	if err := conn.QueryRow(ctx, sqlInserirCaptura, requestIDTeste, "fones", "PRODUTO").Scan(&id); err != nil {
		t.Fatal(err)
	}

	// Act
	err := conn.QueryRow(ctx, sqlInserirCaptura, requestIDTeste, "fones", "PRODUTO").Scan(&id)

	// Assert
	if codigoSQL(err) != "23505" {
		t.Fatalf("esperado unique_violation (23505), obtido %v", err)
	}
}

func TestCapturas_AceitaTodaCategoriaDoContrato(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()

	for _, cat := range domain.Categorias() {
		// Act
		var id string
		err := conn.QueryRow(ctx, sqlInserirCaptura, randUUID(), cat.Slug, string(cat.Tipo)).Scan(&id)

		// Assert
		if err != nil {
			t.Errorf("categoria %s (%s) recusada pelo banco: %v", cat.Slug, cat.Tipo, err)
		}
	}
}

func TestCapturas_RecusaCategoriaETipoIncoerentes(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	casos := [][2]string{
		{"baterias", "PRODUTO"},
		{"fones", "OS"},
		{"assistencia_tecnica", "PRODUTO"},
		{"fones", "SERVICO"},
	}

	for _, c := range casos {
		// Act
		var id string
		err := conn.QueryRow(ctx, sqlInserirCaptura, randUUID(), c[0], c[1]).Scan(&id)

		// Assert
		if codigoSQL(err) != "23514" {
			t.Errorf("%v: esperado check_violation (23514), obtido %v", c, err)
		}
	}
}

func TestSheetTabs_SeedIgualAoContratoNosDoisModos(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()

	for _, modo := range []string{"google", "local"} {
		// Act
		rows, err := conn.Query(ctx, `SELECT name, categoria, ordinal FROM sheet_tabs WHERE source_mode = $1 ORDER BY ordinal`, modo)
		if err != nil {
			t.Fatal(err)
		}
		var obtidas []domain.Categoria
		for rows.Next() {
			var c domain.Categoria
			if err := rows.Scan(&c.Aba, &c.Slug, &c.Ordem); err != nil {
				t.Fatal(err)
			}
			obtidas = append(obtidas, c)
		}
		rows.Close()

		// Assert
		esperadas := domain.Categorias()
		if len(obtidas) != len(esperadas) {
			t.Fatalf("%s: %d abas no banco, %d no contrato", modo, len(obtidas), len(esperadas))
		}
		for i, e := range esperadas {
			o := obtidas[i]
			if o.Aba != e.Aba || o.Slug != e.Slug || o.Ordem != e.Ordem {
				t.Errorf("%s: banco %+v, contrato %s/%s/%d", modo, o, e.Aba, e.Slug, e.Ordem)
			}
		}
	}
}

func inserirAuditoria(ctx context.Context, conn *pgx.Conn, requestID string) error {
	_, err := conn.Exec(ctx, `INSERT INTO audit_log (request_id, user_id, action, payload_hash, target_row)
		VALUES ($1, gen_random_uuid(), 'CAPTURA_APPEND', sha256('x'::bytea), '{"aba":"Fones de Ouvido","linha":2}')`, requestID)
	return err
}

func TestAuditLog_AppendOnlyBloqueiaUpdateDeleteETruncate(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	if err := inserirAuditoria(ctx, conn, requestIDTeste); err != nil {
		t.Fatal(err)
	}
	comandos := map[string]string{
		"UPDATE":   `UPDATE audit_log SET action = 'CAPTURA_APPEND'`,
		"DELETE":   `DELETE FROM audit_log`,
		"TRUNCATE": `TRUNCATE audit_log`,
	}

	for nome, sql := range comandos {
		// Act
		_, err := conn.Exec(ctx, sql)

		// Assert
		if codigoSQL(err) != "42501" {
			t.Errorf("%s deveria ser bloqueado (42501), obtido %v", nome, err)
		}
	}
	var n int
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&n)
	if n != 1 {
		t.Errorf("auditoria deveria continuar com 1 linha, tem %d", n)
	}
}

func TestAuditLog_MesmoRequestNaoDuplica(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	if err := inserirAuditoria(ctx, conn, requestIDTeste); err != nil {
		t.Fatal(err)
	}

	// Act
	err := inserirAuditoria(ctx, conn, requestIDTeste)

	// Assert
	if codigoSQL(err) != "23505" {
		t.Fatalf("esperado unique_violation, obtido %v", err)
	}
}

func TestAuditLog_HashPrecisaSerSHA256(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()

	// Act
	_, err := conn.Exec(ctx, `INSERT INTO audit_log (request_id, user_id, action, payload_hash, target_row)
		VALUES (gen_random_uuid(), gen_random_uuid(), 'CAPTURA_APPEND', '\x01'::bytea, '{}')`)

	// Assert
	if codigoSQL(err) != "23514" {
		t.Fatalf("hash de 1 byte deveria violar o CHECK, obtido %v", err)
	}
}

func TestOutbox_RegrasDeLeaseEProcessed(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	var captureID string
	if err := conn.QueryRow(ctx, sqlInserirCaptura, requestIDTeste, "fones", "PRODUTO").Scan(&captureID); err != nil {
		t.Fatal(err)
	}
	inserir := `INSERT INTO outbox_events (capture_id, aba, status, lease_until, processed_at) VALUES ($1, 'Fones de Ouvido', $2, $3, $4)`
	agora := time.Now()
	casos := []struct {
		nome      string
		status    string
		lease     *time.Time
		processed *time.Time
		codigo    string
	}{
		{"PROCESSING sem lease", "PROCESSING", nil, nil, "23514"},
		{"PENDING com lease", "PENDING", &agora, nil, "23514"},
		{"PROCESSED sem processed_at", "PROCESSED", nil, nil, "23514"},
		{"status desconhecido", "FEITO", nil, nil, "23514"},
		{"PENDING valido", "PENDING", nil, nil, ""},
		{"segundo evento igual para a mesma captura", "PENDING", nil, nil, "23505"},
	}

	for _, c := range casos {
		// Act
		_, err := conn.Exec(ctx, inserir, captureID, c.status, c.lease, c.processed)

		// Assert
		if codigoSQL(err) != c.codigo {
			t.Errorf("%s: esperado codigo %q, obtido %v", c.nome, c.codigo, err)
		}
	}
}

func TestOutbox_ApagarCapturaApagaEventos(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	var captureID string
	if err := conn.QueryRow(ctx, sqlInserirCaptura, requestIDTeste, "fones", "PRODUTO").Scan(&captureID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO outbox_events (capture_id, aba) VALUES ($1, 'Fones de Ouvido')`, captureID); err != nil {
		t.Fatal(err)
	}

	// Act
	_, err := conn.Exec(ctx, `DELETE FROM capturas WHERE id = $1`, captureID)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var n int
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM outbox_events`).Scan(&n)
	if n != 0 {
		t.Errorf("eventos orfaos: %d", n)
	}
}

func TestGoogleSheetConfig_CoerenciaECredencialCifrada(t *testing.T) {
	// Arrange
	conn := bancoMigrado(t)
	ctx := context.Background()
	inserir := `INSERT INTO google_sheet_config (id, enabled, spreadsheet_id, ciphertext, key_version) VALUES ($1, $2, $3, $4, $5)`
	casos := []struct {
		nome   string
		args   []any
		codigo string
	}{
		{"habilitado sem credencial", []any{1, true, "planilha", nil, 1}, "23514"},
		{"desabilitado com credencial", []any{1, false, nil, []byte{1}, 1}, "23514"},
		{"credencial vazia", []any{1, true, "planilha", []byte{}, 1}, "23514"},
		{"id diferente de 1", []any{2, false, nil, nil, nil}, "23514"},
		{"habilitado completo", []any{1, true, "planilha", []byte{1, 2, 3}, 1}, ""},
		{"segunda configuracao", []any{1, false, nil, nil, nil}, "23505"},
	}

	for _, c := range casos {
		// Act
		_, err := conn.Exec(ctx, inserir, c.args...)

		// Assert
		if codigoSQL(err) != c.codigo {
			t.Errorf("%s: esperado codigo %q, obtido %v", c.nome, c.codigo, err)
		}
	}
}

func randUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// totalMigrations is the number of files in migrations/ (001-006).
const totalMigrations = 7
