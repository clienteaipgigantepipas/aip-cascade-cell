package sheets

import (
	"slices"
	"testing"
)

func TestProximaLinha(t *testing.T) {
	cab := []string{"SKU", "NOME"}
	casos := []struct {
		nome     string
		valores  [][]string
		esperado int
		avisos   []Aviso
	}{
		{"planilha vazia", nil, 2, nil},
		{"so cabecalho", [][]string{cab}, 2, nil},
		{"uma linha", [][]string{cab, {"A", "B"}}, 3, nil},
		{"linha so com dado na ultima coluna do layout", [][]string{cab, {"", "B"}}, 3, nil},
		{"dado fora do layout nao conta", [][]string{cab, {"", "", "nota"}}, 2, nil},
		{"espacos e zero-width contam como vazio", [][]string{cab, {" \u00a0", "\u200b\ufeff"}}, 2, nil},
		{"linha vazia no meio nao e reaproveitada", [][]string{cab, {"A"}, {}, {"", ""}, {"C"}}, 6,
			[]Aviso{{Linha: 3, Tipo: AvisoLinhaVaziaNoMeio}, {Linha: 4, Tipo: AvisoLinhaVaziaNoMeio}}},
		{"vazias depois da ultima nao geram aviso", [][]string{cab, {"A"}, {}, {" "}}, 3, nil},
		{"cabecalho vazio ainda reserva a linha 1", [][]string{{}, {}}, 2, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// Arrange (tabela acima) + Act
			linha, avisos := ProximaLinha(c.valores, 2)
			// Assert
			if linha != c.esperado {
				t.Errorf("linha = %d, esperado %d", linha, c.esperado)
			}
			if !slices.Equal(avisos, c.avisos) {
				t.Errorf("avisos = %v, esperado %v", avisos, c.avisos)
			}
		})
	}
}

func TestProximaLinha_NuncaDevolveLinhaComDado(t *testing.T) {
	// Arrange: linhas alternando cheio/vazio
	valores := [][]string{{"cab"}}
	for i := 0; i < 50; i++ {
		if i%3 == 0 {
			valores = append(valores, []string{""})
		} else {
			valores = append(valores, []string{"x"})
		}
	}
	// Act
	linha, _ := ProximaLinha(valores, 1)
	// Assert
	for i := linha - 1; i < len(valores); i++ {
		if !LinhaLimpa(valores[i], 1) {
			t.Fatalf("linha %d escolhida, mas a linha %d tem dado", linha, i+1)
		}
	}
	if linha-2 >= 0 && LinhaLimpa(valores[linha-2], 1) {
		t.Fatalf("a linha anterior (%d) deveria ser a ultima usada", linha-1)
	}
}

func TestAcharFoto1(t *testing.T) {
	// Arrange
	foto := "https://f.blob.upstash.io/captures/a/1.jpg"
	linha := make([]string, 14)
	linha[ColFoto1] = " " + foto + " "
	outra := make([]string, 14)
	outra[ColFoto1] = "https://f.blob.upstash.io/captures/a/2.jpg"
	cabecalho := make([]string, 14)
	cabecalho[ColFoto1] = foto // o cabecalho nunca conta
	valores := [][]string{cabecalho, outra, {"curta"}, linha}
	// Act
	n, ok := AcharFoto1(valores, foto)
	_, vazio := AcharFoto1(valores, "  ")
	_, ausente := AcharFoto1(valores, "https://f.blob.upstash.io/captures/z.jpg")
	// Assert
	if !ok || n != 4 {
		t.Errorf("achou %d %v, esperado 4", n, ok)
	}
	if vazio || ausente {
		t.Error("nao deveria achar")
	}
}

func TestCelulaVazia(t *testing.T) {
	// Arrange + Act + Assert
	for _, v := range []string{"", " ", "\t\n", "\u00a0", "\u200b", "\ufeff \u200d"} {
		if !CelulaVazia(v) {
			t.Errorf("%q deveria ser vazia", v)
		}
	}
	for _, v := range []string{"0", "-", ".", "a "} {
		if CelulaVazia(v) {
			t.Errorf("%q nao e vazia", v)
		}
	}
}
