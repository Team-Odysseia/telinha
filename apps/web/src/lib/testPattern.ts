// Padrão de teste para o publicador de desenvolvimento: 1280×720 a 30 fps,
// com bastante movimento (parecido com jogo) e a hora atual desenhada.
export function createTestPattern(): MediaStream {
  const canvas = document.createElement("canvas");
  canvas.width = 1280;
  canvas.height = 720;
  const ctx = canvas.getContext("2d")!;
  let t = 0;
  const timer = setInterval(() => {
    t++;
    const g = ctx.createLinearGradient(0, 0, 1280, 720);
    g.addColorStop(0, `hsl(${t % 360},70%,40%)`);
    g.addColorStop(1, `hsl(${(t + 180) % 360},70%,25%)`);
    ctx.fillStyle = g;
    ctx.fillRect(0, 0, 1280, 720);
    for (let i = 0; i < 24; i++) {
      ctx.fillStyle = `hsl(${(i * 37 + t * 3) % 360},80%,60%)`;
      const x = (Math.sin((t + i * 20) / 30) * 0.5 + 0.5) * 1180;
      const y = 60 + (Math.cos((t + i * 13) / 23) * 0.5 + 0.5) * 560;
      ctx.fillRect(x, y, 100, 60);
    }
    ctx.fillStyle = "#fff";
    ctx.font = "bold 64px sans-serif";
    ctx.fillText(`Telinha · teste · ${new Date().toLocaleTimeString()}`, 60, 400);
  }, 1000 / 30);

  const stream = canvas.captureStream(30);
  // Um tom baixo para testar o caminho do áudio.
  try {
    const ac = new AudioContext();
    const osc = ac.createOscillator();
    const gain = ac.createGain();
    gain.gain.value = 0.03;
    osc.frequency.value = 440;
    const dest = ac.createMediaStreamDestination();
    osc.connect(gain).connect(dest);
    osc.start();
    dest.stream.getAudioTracks().forEach((tr) => stream.addTrack(tr));
    stream.getVideoTracks()[0]?.addEventListener("ended", () => void ac.close());
  } catch {
    // Sem áudio: tudo bem.
  }
  stream.getVideoTracks()[0]?.addEventListener("ended", () => clearInterval(timer));
  return stream;
}
