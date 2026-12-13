# Fresta

Bancada de pesquisa sobre exfiltração de dados por canais físicos em redes isoladas (*air-gap*),
do ponto de vista da defesa. Os canais de ataque entram como **sondas mínimas de medição**; o
produto são as lições de defesa: o que detecta, o que bloqueia, a que custo.

Fase 1: canal acústico (audível e ultrassom próximo).
Fase 2: canal pela tela, lido por câmera (grade visível, grade sutil e brilho).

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
- **Sonda de tela** (`internal/optico`): três modos, do mais visível ao mais discreto. A grade
  visível mostra quadros de células em 4 níveis de cinza. A grade sutil usa contraste de poucos por
  cento em pares complementares (+δ e depois -δ). O modo brilho varia a tela inteira em poucos por
  cento. Os três usam a mesma camada de enlace.
- **Câmera simulada** (`internal/optico/camera.go`): tamanho da tela na imagem pela distância e
  pelo ângulo, transmissividade da tela (com e sem película de privacidade), reflexo da luz
  ambiente, exposição integrando os quadros de 60 Hz, ganho automático, ruído do sensor, gama,
  8 bits e compressão de vídeo como zona morta temporal. Celular e câmera de segurança.
- **Defesas da tela**: película de privacidade, conteúdo dinâmico na tela, compressão do vídeo,
  luz ambiente, um índice de perceptibilidade humana (curvas de cintilação de de Lange e Kelly) e
  um detector que observa a saída de vídeo do próprio computador.
- **Bancada** (`internal/bancada`): roda tudo em paralelo e gera, por canal, `ensaios-*.csv`,
  `deteccao-*.csv` e `relatorio-*.md`, com a matriz canal × controle.

## Uso

```
go build -o fresta.exe ./cmd/fresta
fresta bancada -n 10 -saida resultados                 # som e tela
fresta bancada -n 10 -canal optico -saida resultados   # só a tela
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
- Na tela, a câmera é suposta já apontada e recortada (o registro geométrico é problema resolvido,
  como no Panthera Sussurro). A compressão de vídeo é um modelo simples. Os conteúdos legítimos
  são sintéticos.
- Escopo ético: a sonda só transmite dados entregues explicitamente, roda à vista e não tem
  infecção, persistência, coleta automática nem ocultação. Nada disso é necessário para as
  perguntas de defesa.

## Próximas fases

3. LEDs de teclado e de status.
4. Canais de hardware (carga de CPU, ventoinha, ruído elétrico, vibração).
5. Calibração com gravações reais e capítulo de resultados.
