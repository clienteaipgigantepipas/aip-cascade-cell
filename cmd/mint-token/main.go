// Command mint-token issues the HS256 JWT the PWA, the API and the qr-service
// accept, as the AIP-CASCADE mint-token does, with this shop's roles:
//
//	JWT_SECRET=... mint-token -sub <UUID do funcionario> -role operador|tecnico|admin [-days 30]
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	diasPadrao = 30
	diasMax    = 366
	minSegredo = 32
)

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, time.Now); err != nil {
		fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer, agora func() time.Time) error {
	flags := flag.NewFlagSet("mint-token", flag.ContinueOnError)
	flags.SetOutput(stderr)
	sub := flags.String("sub", "", "UUID do funcionario")
	papel := flags.String("role", "", "papel: operador, tecnico ou admin")
	dias := flags.Int("days", diasPadrao, "validade em dias (1-366)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("argumentos posicionais inesperados")
	}
	token, err := emitir([]byte(getenv("JWT_SECRET")), *sub, *papel, *dias, agora())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, token)
	return err
}

func emitir(segredo []byte, sub, papel string, dias int, agora time.Time) (string, error) {
	if len(segredo) < minSegredo {
		return "", fmt.Errorf("JWT_SECRET precisa estar definido e ter pelo menos %d bytes", minSegredo)
	}
	id, err := uuid.Parse(sub)
	if err != nil {
		return "", errors.New("-sub precisa ser o UUID do funcionario")
	}
	switch papel {
	case "operador", "tecnico", "admin":
	default:
		return "", errors.New("-role deve ser operador, tecnico ou admin")
	}
	if dias < 1 || dias > diasMax {
		return "", fmt.Errorf("-days deve ficar entre 1 e %d", diasMax)
	}
	claims := jwt.MapClaims{
		"sub":  id.String(),
		"role": papel,
		"iat":  agora.Unix(),
		"exp":  agora.Add(time.Duration(dias) * 24 * time.Hour).Unix(),
	}
	assinado, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(segredo)
	if err != nil {
		return "", fmt.Errorf("assinando o JWT: %w", err)
	}
	return assinado, nil
}
