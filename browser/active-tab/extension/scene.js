// Trusted illustration geometry. No page or session data enters the SVG.
const palettes=[
['#101f52','#3d67b5','#8ecfff','#fafaff','#5c8fc7','#315f9a','#233f78','#122854','#80c8fc','#175299','#11244b','#8fdfff'],
['#392962','#a2649d','#ffb386','#fff5cf','#a46a93','#744c83','#493c73','#241f4f','#ffb798','#825895','#282552','#ffdfaa'],
['#06364a','#0b889d','#9bebd8','#f2ffec','#59b1b9','#348397','#105878','#093a50','#86f1da','#127f98','#083d5a','#9cffe8']];
function ocean(n,k){
 const [top,mid,low,sun,far,ridge,near,dark,aqua,sea,deep,shine]=palettes[n];
 const id='scene'+k;
 const fill=x=>'url(#'+id+x+')';
 const gradient=(key,c1,c2,c3,middle=0.55)=>'<linearGradient id="'+id+key+'" x2="0" y2="1"><stop stop-color="'+c1+'"/><stop offset="'+middle+'" stop-color="'+c2+'"/><stop offset="1" stop-color="'+c3+'"/></linearGradient>';
 const sx=[241,168,89][n],sy=[39,77,45][n];
 const x=[145,173,198][n];
 let seed=41+n;
 const random=()=> (seed=seed*16807%2147483647)/2147483647;
 let stars='',waves='',trees='';
 for(let j=0;j<66;j++){
    let px=random()*336,py=random()*72;
    if(Math.hypot(px-sx,py-sy)<21)continue;
    stars+='<circle cx="'+px+'" cy="'+py+'" r="'+(.2+random()*.65)+'" opacity="'+(.15+random()*.64)+'"/>';
 }
 for(let j=0;j<230;j++){
    let y=96+random()*62,px=random()*340,l=1+random()*14;
    let lit=Math.abs(px-sx)<(y-76)*.55;
    waves+='<path d="M'+px+' '+y+'h'+l+'" stroke="'+(lit?sun:random()>.35?shine:deep)+'" stroke-width="'+(.25+random()*.85)+'" opacity="'+(.08+random()*(lit?.8:.37))+'"/>';
 }
 for(let j=0;j<50;j++){
    let pos=random(),w=pos*71,tx=j%2?w:336-w*.9,y=95-(1-pos)*(j%2?19:14),scale=.15+random()*(1-pos)*1.18;
    trees+='<path transform="translate('+tx+' '+y+') scale('+scale+')" d="M0-23 -3-13 -1.7-13 -4-8 -2.3-8 -5-2 -1-2 -1 3 1 3 1-2 5-2 2-8 4-8 1.7-13 3-13Z"/>';
 }
 return `<svg viewBox="0 0 336 154" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
 <defs>
 ${gradient('sky',top,mid,low,.64)}
 ${gradient('sea',aqua,sea,deep,.43)}
 ${gradient('sail','#ffffff','#e2f2ff','#83b5ed',.7)}
 <radialGradient id="${id}glow"><stop stop-color="${sun}" stop-opacity=".65"/><stop offset="1" stop-color="${sun}" stop-opacity="0"/></radialGradient>
 <linearGradient id="${id}beam"><stop stop-color="${sun}" stop-opacity="0"/><stop offset="1" stop-color="${sun}" stop-opacity=".53"/></linearGradient>
 </defs>
 <path fill="${fill('sky')}" d="M0 0H336V100H0z"/>
 <g fill="#fff" opacity="${n===0?1:.45}">${stars}</g>
 <circle fill="${fill('glow')}" cx="${sx}" cy="${sy}" r="83"/>
 <circle fill="${sun}" cx="${sx}" cy="${sy}" r="${[13,27,16][n]}"/>
 <g fill="${sun}" opacity=".32">
 <path d="M-9 51h71l-9-2-20-.5-18-4zm221 11 28-2 10-3 15 2 7 2 48 1zM84 73l17-2 3-1h16l13 3z"/>
 <path d="M252 32h67l-8-2-16-.5-10-2-16 3zM33 67h49l-14-4-17 2z"/></g>
 <g fill="${sun}" class="spark"><path d="m74 25 1 4 4 1-4 1-1 4-1-4-4-1 4-1zm128 17 .7 3 3 .7-3 .7-.7 3-.7-3-3-.7 3-.7z"/></g>
 <g fill="none" stroke="${dark}" stroke-width="1.1" stroke-linecap="round"><path d="M99 50q4 0 5 3 2-4 6-4m-21 9q3 0 4 2 1-3 4-3m116 6q3-1 4 2 2-3 5-3"/></g>
 <path fill="${far}" d="M0 63 28 70 51 65 64 71 72 70 96 82 112 79 134 88 150 87 164 90 176 89 205 81 222 83 250 71 260 74 284 64 299 69 336 48V101H0z"/>
 <path fill="${ridge}" d="M0 55 16 61 25 62 44 73 68 76 83 83 98 84 134 94 189 94 219 89 237 88 249 83 268 80 275 76 293 74 310 62 336 57V100H0z"/>
 <path fill="${near}" d="M0 71 38 78 44 82 59 84 72 88 96 91 112 97 214 97 237 92 262 89 279 85 297 84 318 75 336 68V100H0z"/>
 <path fill="${fill('sea')}" d="M0 95H336V154H0z"/>
 <ellipse cx="${sx}" cy="121" rx="25" ry="51" fill="${fill('glow')}" opacity=".35"/>
 <g stroke-linecap="round">${waves}</g>
 <g class="spark" opacity=".78" stroke="${sun}" stroke-linecap="round" transform="translate(${sx} 96)"><path d="M-6 1h13M-2 3h10m-20 2h12m-6 3h12m-3 4h6m-16 0h3m-4 4h12m2 3h10m-18 2h10m-17 4h7m7 3h9m-21 4h8m2 0h4m3 5h7m-23 1h9m-5 4h8m-14 5h7m5 4h6"/></g>
 <g fill="${dark}">${trees}
 <path d="M0 73q38 13 59 15l7 4 22 5-24 1-12 2H0zm336 7-40 6-29 7-31 4 15 2 24 1h61z"/></g>
 <g transform="translate(268 69)">
 <path fill="${fill('beam')}" d="M-95-19 0-5v3L-95 8z"/>
 <path d="M-5 23 -3-1H3L5 23Z" fill="#f6f4ec"/><path d="M0-1H3L5 23H1Z" fill="${far}"/>
 <path fill="${dark}" d="M-5-1h10v2H-5zm0-5 5-4 5 4zM-1 17h2v6h-2zm-9 1 3-3 4 3v5h-7z"/>
 <path d="M-3-6h6v5h-6z" fill="${sun}"/><circle fill="${fill('glow')}" cy="-4" r="11"/>
 </g>
 <g transform="translate(${x} 111)">
 <g opacity=".37" stroke="#e1efff" stroke-linecap="round"><path d="M-18 3H20M-14 6H9m-28 4h29m-20 4H4m-12 4h6m-8 5h5m-8 4h11m-3 6h5"/></g>
 <path d="M-112 5Q-56 9-26 0L12-1 26-4 9 2Q-7 4-44 5L-87 9Z" fill="${shine}" opacity=".6"/>
 <g class="boat">
 <path d="M1-65V-2" stroke="${dark}" stroke-width="1.4"/>
 <path d="M0-63-11-61 0-58Z" fill="#ffad69"/>
 <path d="M-1-60Q-9-37-34-11L-1-14Z" fill="${fill('sail')}"/>
 <path d="M-1-60Q-4-32-34-11Q-14-32-1-60" fill="#fff" opacity=".85"/>
 <path d="M4-53 4-14 30-11Q14-25 4-53" fill="${fill('sail')}"/>
 <path d="M-15-5-10-10H5L12-5Z" fill="#d7ecff"/>
 <path d="M-10-7H4" stroke="#204476" stroke-width="1.8" stroke-dasharray="4 1.4"/>
 <path d="M-31-6Q1-4 34-9L22 0H-23Z" fill="#102543"/>
 <path d="M-32-7Q-6-5 34-10L32-8Q-4-3-31-5Z" fill="#fcf4db"/>
 <path d="M-41 0Q-22-2-5 0T27-2L34-1 21 1H-37Z" fill="#dafbff"/>
 </g></g>
 <path d="M0 132 8 131 24 139 39 141 52 151 87 154H0zm336-6-20 8-19 4-11 9-33 7h83z" fill="${dark}" opacity=".8"/>
 <path d="M0 141 16 144 23 148 43 154H0zm336-3-8 3-8 1-10 7-26 5h52z" fill="${top}"/>
 </svg>`;
}

function paintScene(index) {
  const scene = document.querySelector('.scene');
  if (scene.dataset.sky === String(index)) return;
  scene.dataset.sky = String(index);
  const svg = new DOMParser().parseFromString(ocean(index, 0), 'image/svg+xml');
  scene.replaceChildren(document.importNode(svg.documentElement, true));
}
