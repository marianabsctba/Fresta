# Fresta

Bancada de pesquisa sobre exfiltração de dados por canais físicos em redes isoladas (*air-gap*),
do ponto de vista da defesa. Os canais de ataque entram como **sondas mínimas de medição**; o
produto são as lições de defesa: o que detecta, o que bloqueia, a que custo.

Fase 1: canal acústico (audível e ultrassom próximo).

## Pergunta

Qual é o equilíbrio entre taxa, alcance, perceptibilidade e detectabilidade de cada canal físico,
e quanto cada controle de defesa reduz o canal, medido de forma comparável?

## Como funciona

```
sonda (modem MFSK) ──► sala simulada ──► receptor ──► medição
                         │                              │
                 controles de defesa             sucesso, alcance,
           (filtro de saída, volume, jamming,     vazão, SER
              mascaramento) e detector
```

- **Camada de enlace comum** (`internal/enlace`): quadro, Reed-Solomon com apagamentos, CRC-32 e
  branqueamento. Os próximos meios físicos usam a mesma camada, para que a diferença medida venha
  do meio e não da implementação.
- **Sonda acústica** (`internal/acustico`): MFSK portado do Panthera Sussurro, em três modos
  (audível rápido, audível robusto, ultrassom de 18 a 19,6 kHz).
- **Sala simulada** (`internal/sala`): grandezas físicas (dB SPL, metros, RT60). Alto-falante,
  espalhamento, absorção do ar, reverberação, relógio diferente no receptor, ruído ambiente,
  microfone. Cada fonte de aleatoriedade tem o seu gerador, então o ensaio com controle é pareado
  de verdade com o ensaio sem controle.
- **Defesas** (`internal/defesa` e campos de controle do cenário): passa-baixa na saída de áudio,
  limite de volume, interferência ultrassônica, mascaramento sonoro e um detector espectral
  simples, avaliado contra sons legítimos (voz, música, notificações, beacon de sala de reunião).
- **Bancada** (`internal/bancada`): roda tudo em paralelo e gera `ensaios.csv`, `deteccao.csv` e
  `relatorio.md`, com a matriz canal × controle.

## Uso

```
go build -o fresta.exe ./cmd/fresta
fresta bancada -n 10 -saida resultados
```

Validação com aparelhos reais (a carga é transmitida às claras):

```
fresta gerar -modo ultrassom -texto "teste" -saida sinal.wav
fresta receber -entrada gravacao.wav
fresta detectar -entrada gravacao.wav
fresta simular -entrada sinal.wav -distancia 2 -ambiente escritorio -saida simulado.wav
```

## Limites

- Os números da bancada vêm de um modelo. Servem para comparar controles entre si; os valores
  absolutos precisam ser calibrados com gravações reais (próximo passo).
- Os sons legítimos são sintéticos. O detector precisa ser revalidado com áudio real de escritório.
- Escopo ético: a sonda só transmite dados entregues explicitamente, roda à vista e não tem
  infecção, persistência, coleta automática nem ocultação. Nada disso é necessário para as
  perguntas de defesa.

## Próximas fases

2. Canal óptico pela tela (visível e quase imperceptível) com câmera simulada.
3. LEDs de teclado e de status.
4. Canais de hardware (carga de CPU, ventoinha, ruído elétrico, vibração).
5. Calibração com gravações reais e capítulo de resultados.
