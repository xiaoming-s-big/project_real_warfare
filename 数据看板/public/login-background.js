/* Login-only canvas. No dependencies and no access to credential fields. */
(() => {
    const screen = document.getElementById('login-screen');
    const canvas = document.getElementById('login-starfield');
    const ctx = canvas?.getContext('2d');
    if (!screen || !ctx) return;
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    let width = 0, height = 0, frame = 0, last = 0;
    let stars = [];
    const pointer = { x: -1000, y: -1000 };
    const constellation = [[.12,.26],[.21,.30],[.30,.24],[.37,.33],[.40,.47],[.30,.53],[.25,.40]];
    function resize() {
        width = screen.clientWidth; height = screen.clientHeight;
        const ratio = Math.min(devicePixelRatio || 1, 2);
        canvas.width = width * ratio; canvas.height = height * ratio;
        ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
        stars = Array.from({ length: Math.min(85, Math.max(25, Math.floor(width * height / 18000))) }, () => ({
            x: Math.random() * width, y: Math.random() * height,
            vx: (Math.random() - .5) * .16, vy: (Math.random() - .5) * .16,
            radius: Math.random() * 1.3 + .6, phase: Math.random() * Math.PI * 2
        }));
    }
    function draw(time) {
        ctx.clearRect(0, 0, width, height);
        const shiftX = pointer.x < 0 ? 0 : (pointer.x / width - .5) * 10;
        const shiftY = pointer.y < 0 ? 0 : (pointer.y / height - .5) * 10;
        ctx.lineWidth = .7;
        for (let i = 0; i < stars.length; i++) {
            const star = stars[i];
            if (!motion.matches) {
                star.x = (star.x + star.vx + width) % width;
                star.y = (star.y + star.vy + height) % height;
            }
            ctx.fillStyle = `rgba(128,204,255,${.35 + Math.sin(time / 1800 + star.phase) * .2})`;
            ctx.beginPath(); ctx.arc(star.x, star.y, star.radius, 0, Math.PI * 2); ctx.fill();
            for (let j = i + 1; j < stars.length; j++) {
                const other = stars[j];
                const distance = Math.hypot(star.x - other.x, star.y - other.y);
                if (distance < 130) {
                    ctx.strokeStyle = `rgba(76,160,238,${(1 - distance / 130) * .18})`;
                    ctx.beginPath(); ctx.moveTo(star.x, star.y); ctx.lineTo(other.x, other.y); ctx.stroke();
                }
            }
            const distance = Math.hypot(star.x - pointer.x, star.y - pointer.y);
            if (distance < 180 && !motion.matches) {
                ctx.strokeStyle = `rgba(80,220,255,${(1 - distance / 180) * .45})`;
                ctx.beginPath(); ctx.moveTo(star.x, star.y); ctx.lineTo(pointer.x, pointer.y); ctx.stroke();
            }
        }
        const points = constellation.map(([x,y]) => [x * width + shiftX, y * height + shiftY]);
        ctx.strokeStyle = 'rgba(90,185,255,.35)'; ctx.lineWidth = 1;
        ctx.beginPath(); points.forEach(([x,y],i) => i ? ctx.lineTo(x,y) : ctx.moveTo(x,y)); ctx.stroke();
        points.forEach(([x,y],i) => {
            const glow = ctx.createRadialGradient(x,y,0,x,y,18);
            glow.addColorStop(0,'rgba(126,220,255,.6)'); glow.addColorStop(1,'rgba(126,220,255,0)');
            ctx.fillStyle = glow; ctx.fillRect(x-18,y-18,36,36);
            ctx.fillStyle = '#c7edff'; ctx.beginPath(); ctx.arc(x,y,i === 0 ? 3 : 2,0,Math.PI*2); ctx.fill();
        });
    }
    function tick(time) {
        frame = 0;
        if (screen.hidden || document.hidden) return;
        if (time - last >= 32) { draw(time); last = time; }
        if (!motion.matches) frame = requestAnimationFrame(tick);
    }
    function sync() {
        cancelAnimationFrame(frame); frame = 0;
        if (screen.hidden || document.hidden) return;
        resize(); draw(0);
        if (!motion.matches) frame = requestAnimationFrame(tick);
    }
    screen.addEventListener('pointermove', event => {
        const bounds = screen.getBoundingClientRect();
        pointer.x = event.clientX - bounds.left; pointer.y = event.clientY - bounds.top;
    });
    screen.addEventListener('pointerleave', () => { pointer.x = pointer.y = -1000; });
    new MutationObserver(sync).observe(screen, { attributes: true, attributeFilter: ['hidden'] });
    window.addEventListener('resize', sync);
    document.addEventListener('visibilitychange', sync);
    motion.addEventListener('change', sync);
    sync();
})();