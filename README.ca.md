# goisam-tui

[![CI](https://github.com/jncss/goisam-tui/actions/workflows/ci.yml/badge.svg)](https://github.com/jncss/goisam-tui/actions/workflows/ci.yml)

[English](README.md) · **Català**

Aplicació de terminal a pantalla completa per gestionar bases de dades
[goisam](https://github.com/jncss/goisam): obre qualsevol fitxer, sense conèixer-ne les estructures de Go.

![Els registres d'una taula, per ordre de nom i només els d'una ciutat, amb un de triat i les tecles a sota](docs/records-ca.png)

- **Registres**: recórrer taules de qualsevol mida, filtrar per qualsevol camp, ordenar per qualsevol
  índex, afegir, editar, copiar i esborrar, i seguir les referències entre taules en els dos sentits.
- **Estructura**: fer, buidar i esborrar taules i canviar-ne el nom; afegir, esborrar i canviar el nom de
  camps i índexs; posar referències.
- **Fitxer**: comprovar, fer còpies de seguretat i restaurar-les, i compactar; bolcar en JSON i
  carregar-ho; convertir els fitxers de la versió anterior del format.

Els formularis estan fets amb [ginput](https://github.com/jncss/ginput).

## Instal·lar-la

Cal Go 1.26 o posterior.

```bash
go install github.com/jncss/goisam-tui@latest
```

```
goisam-tui [-ro] [-lang en|ca] [fitxer]
goisam-tui -version
```

| Opció | |
|---|---|
| `-ro` | Obre el fitxer només per llegir |
| `-lang` | `en` o `ca`. Si no es diu, l'idioma del sistema si és un d'aquests, o l'anglès |
| `-version` | Diu la versió de l'aplicació i la de goisam. També surten al primer menú, a l'ajuda i a la informació del fitxer |

Els colors són els que té el terminal, i es llegeixen amb el fons fosc o clar. Amb la variable
[`NO_COLOR`](https://no-color.org) no n'hi ha cap.

Sense cap fitxer, comença amb un menú per obrir-ne un, fer-ne un de nou, convertir-ne un d'antic, fer un
dump, carregar-lo o restaurar una còpia.

## Convertir, bolcar i carregar

Són en aquest primer menú i, amb un fitxer obert, al de la tecla `m`.

- **Convertir un fitxer antic** fa un fitxer nou a partir d'un amb la versió anterior del format, que
  goisam ja no obre. L'antic no es toca. En obrir un fitxer així, també ho ofereix.
- **Bolcar (dump)** escriu totes les taules, o una, en JSON, amb un registre per línia.
- **Carregar (load)** afegeix un dump al fitxer obert o, des del primer menú, en fa un fitxer nou. O es
  carrega tot o no es carrega res.

Fan el mateix que `goisam upgrade`, `goisam dump` i `goisam load`, i els dumps són iguals. Si un fitxer és
massa antic per convertir-lo, feu-ne el dump amb el goisam que el va fer i carregueu-lo aquí.

## Tecles

`?` mostra les de cada pantalla. A totes, `Esc` torna enrere, `F5` torna a llegir les dades
i `q` surt. Als formularis, `Esc` cancel·la, o tanca la llista si n'hi ha una d'oberta.
Si hi ha canvis, demana un segon `Esc` abans de descartar-los.

| Taules | | Registres | |
|---|---|---|---|
| `Retorn` | Registres | `Retorn` | Mostra tot el registre |
| `s` | Estructura | `a` `e` `c` `d` | Afegeix, edita, copia, esborra |
| `a` | Taula nova | `f` `F` | Afegeix un filtre, els treu tots |
| `n` | Canvia el nom | `o` `r` | Tria l'ordre, el gira |
| `x` | Buida | `g` | Registres que es refereixen a aquest |
| `d` | Esborra | `t` | Mostra el camp com a data, o com a número |
| `m` | Menú del fitxer | `←` `→` | Selecciona un camp |

En un registre, `Retorn` sobre una referència mostra l'altre registre, i `←` `→` l'anterior i el següent.

A l'estructura, `a` afegeix un camp, `i` un índex, `n` canvia el nom, `d` esborra, `l` posa una
referència i `t` marca un camp `int64` com a data, o en treu la marca.

## Val la pena saber-ho

- **Altres programes.** El fitxer s'obre en
  [mode compartit](https://github.com/jncss/goisam/blob/master/docs/ca/07-file.md#diversos-processos): els
  programes que també fan servir `Options.Shared` hi poden treballar alhora. Si un programa el té obert
  sense `Shared`, aquí no es pot obrir, i al revés. Al costat de la base de dades hi queda un fitxer `-readers`.
- **Els canvis es desen de seguida**, cadascun en una transacció. Si un altre programa ha canviat un
  registre des que es va mostrar, no se sobreescriu ni s'esborra.
- **No es pot desfer res.** Per buidar o esborrar una taula, o esborrar un camp, cal escriure'n el nom.
- **No es crida `Validate`**: aquí no se saben les regles que un programa té a les estructures de Go.
- **Les dates** són en UTC. goisam les desa com a `int64`, i des de la 0.18 el fitxer marca quins camps
  són dates. Els que no tenen la marca es mostren com a dates si tots els seus valors ho semblen. A
  l'estructura, `t` canvia la marca, que també veuen els altres programes; als registres, només com es
  mostren. Si un programa Go obre la taula amb una estructura, la marca torna a ser la que aquesta diu.
- **Les operacions llargues** es poden aturar amb `Esc`. Les que fan un fitxer no en deixen cap a mitges.
- **NULL i textos buits.** En un camp que pot ser NULL, no posar-hi res és NULL i `""` és un text buit.
- **Els textos amb salts de línia** o altres caràcters de control s'editen amb `\n` i similars.
- La clau primària d'un registre no es pot editar: feu-ne una còpia i esborreu l'antic.
- Les taules noves tenen una clau d'un sol camp. Les de clau composta es poden fer servir, però no crear aquí.

## Proves

```bash
go test -race ./...
```

Les que fan servir tota l'aplicació, en un pseudoterminal, només s'executen a Linux.

`make check` fa totes les comprovacions de la CI, i `make help` mostra la resta: compilar, executar, instal·lar…

## Llicència

[MIT](LICENSE)
