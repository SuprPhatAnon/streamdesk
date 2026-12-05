"use strict";
const emoteBounce = (() => {
  const defaults = {enabled:true, size:64, duration:8, max:80, speed:900, style:"mix"};
  const safeURL = /^https:\/\/(static-cdn\.jtvnw\.net\/emoticons\/v2\/[A-Za-z0-9_-]{1,64}\/(static|animated)\/dark\/2\.0|cdn\.betterttv\.net\/emote\/[A-Za-z0-9_-]{1,64}\/2x|cdn\.7tv\.app\/emote\/[A-Za-z0-9_-]{1,64}\/2x\.webp)$/;
  const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');
  let config = defaults, enabled = false, particles = [], frame = 0, last = 0;
  function clear() {
    cancelAnimationFrame(frame); frame = 0; last = 0;
    for (const p of particles) p.node.remove();
    particles = [];
  }
  function configure(value, alertsEnabled) {
    config = {...defaults, ...value};
    enabled = !!alertsEnabled && config.enabled;
    clear();
  }
  function animate(now) {
    const dt = last ? Math.min((now-last)/1000, .05) : 0;
    last = now;
    particles = particles.filter(p => {
      const remaining = p.expires - now;
      if (remaining <= 0 || !p.node.isConnected) { p.node.remove(); return false; }
      const maxX = Math.max(0, innerWidth-p.size), maxY = Math.max(0, innerHeight-p.size);
      if (!reducedMotion.matches) {
        if (p.style === 'spiral') {
          const angle = dt*2, vx = p.vx;
          p.vx = vx*Math.cos(angle)-p.vy*Math.sin(angle);
          p.vy = vx*Math.sin(angle)+p.vy*Math.cos(angle);
        }
        if (p.style === 'fountain') p.vy += config.speed*dt;
        p.x += p.vx*dt; p.y += p.vy*dt;
        p.rotation += p.spin*dt;
        if (p.style === 'rain' && p.y >= maxY) p.y=0;
      }
      if (p.x <= 0) { p.x=0; p.vx=Math.abs(p.vx); }
      if (p.x >= maxX) { p.x=maxX; p.vx=-Math.abs(p.vx); }
      if (p.y <= 0) { p.y=0; p.vy=Math.abs(p.vy); }
      if (p.y >= maxY) { p.y=maxY; p.vy=-Math.abs(p.vy); }
      p.node.style.transform = `translate(${p.x}px,${p.y}px)`;
      for (const img of p.node.children) img.style.transform = `rotate(${p.rotation}deg)`;
      p.node.style.opacity = Math.min(1, remaining/500);
      return true;
    });
    frame = particles.length ? requestAnimationFrame(animate) : 0;
    if (!frame) last=0;
  }
  function burst(event, offset=0) {
    const age = Date.now()+offset-Date.parse(event.at);
    if (!enabled || !Number.isFinite(age) || age>5000 || age < -5000 || !Array.isArray(event.items)) return;
    const root = document.getElementById('emote-bounce');
    const styles=['bounce','explosion','rain','fountain','spiral'];
    let style=event.style || config.style;
    if (style === 'mix') style=styles[Math.floor(Math.random()*styles.length)];
    if (!styles.includes(style)) style='bounce';
    const originX=innerWidth*(.25+Math.random()*.5), originY=innerHeight*(.25+Math.random()*.5);
    for (const layers of event.items.slice(0,200)) {
      if (!Array.isArray(layers) || !layers.length || layers.length>4 || !layers.every(url=>typeof url==='string' && safeURL.test(url))) continue;
      if (particles.length >= config.max) { if (style === 'bounce') break; particles.shift().node.remove(); }
      const node=document.createElement('div');node.className='bouncing-emote';node.dataset.effect=style;
      const size=Math.min(config.size*(style === "bounce" ? 1 : .65+Math.random()*.7),innerWidth,innerHeight);
      node.style.width=node.style.height=`${size}px`;
      for (const url of layers) {
        const img=document.createElement('img');img.alt='';img.referrerPolicy='no-referrer';img.draggable=false;
        img.onerror=()=>node.remove();img.src=url;node.append(img);
      }
      let x=Math.random()*Math.max(0,innerWidth-size), y=Math.random()*Math.max(0,innerHeight-size);
      let angle=Math.random()*Math.PI*2;
      const speed=config.speed*(style === 'bounce' ? 1 : .65+Math.random()*.7);
      if (style === 'explosion' || style === 'spiral') { x=originX-size/2; y=originY-size/2; }
      if (style === 'fountain') { x=innerWidth/2-size/2; y=innerHeight-size; angle=-Math.PI/2+(Math.random()-.5)*1.2; }
      if (style === 'rain') { y=0; angle=Math.PI/2+(Math.random()-.5)*.5; }
      node.style.transform=`translate(${x}px,${y}px)`;
      root.append(node);
      particles.push({node,size,x,y,style,rotation:0,spin:style === "bounce" ? 0 : (Math.random()-.5)*360,vx:Math.cos(angle)*speed,vy:Math.sin(angle)*speed,expires:performance.now()+config.duration*1000});
    }
    if (particles.length && !frame) frame=requestAnimationFrame(animate);
  }
  return {configure, burst, clear};
})();
