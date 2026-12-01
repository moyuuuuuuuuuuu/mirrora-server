"""Replay and cache segmentation evidence for a retained sequence, no AI calls."""
import argparse,json,io
from pathlib import Path
import numpy as np
from types import SimpleNamespace
from PIL import Image,ImageDraw
from body_guard import BodyGuard
from garment_guard import GarmentGuard
from face_guard import decode
from matte import estimate_background_hint,png_options

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--run',required=True);p.add_argument('--diagnostics',required=True);p.add_argument('--output',required=True)
    p.add_argument('--cached-only',action='store_true',help='Reuse retained masks; no new segmentation or pose inference')
    p.add_argument('--chain',action='store_true',help='Use each repaired composite as the next source, resegmenting it')
    p.add_argument('--base-underlayer',action='store_true',help='Synthetic fixture only: explicitly use base trousers as known underlayer')
    p.add_argument('--background-from-raw',action='store_true',help='Attach measured raw-generation background evidence to legacy face PNGs without changing RGBA')
    args=p.parse_args();run=Path(args.run);diag=Path(args.diagnostics);out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
    manifest=json.loads((run/'results.json').read_text());base=(run/'display.png').read_bytes()
    if args.cached_only:
        pose=np.load(out/'round-1.npz')['pose']
        cloth=GarmentGuard.__new__(GarmentGuard);cloth.body_guard=SimpleNamespace(locate=lambda _:pose)
    else:
        guard=BodyGuard();cloth=GarmentGuard(guard);pose=guard.locate(base)
    overview=Image.new('RGB',(750,960),(238,235,229));draw=ImageDraw.Draw(overview);previous=None
    for index,job in enumerate(manifest['attempts']):
        root=diag/job['id'];source=base if not job['parent'] else (diag/job['parent']/'body.png').read_bytes()
        if args.chain:source=base if previous is None else previous
        result=(root/'face.png').read_bytes();cache=out/f'round-{index+1}.npz'
        if args.background_from_raw:
            raw=next((root/n for n in ['raw.png','raw.jpg','raw.webp'] if (root/n).exists()),None)
            if raw is None:raise ValueError('raw generation required for background evidence')
            with Image.open(raw) as im:hint=estimate_background_hint(im)
            (out/f'round-{index+1}-background.json').write_text(json.dumps(hint))
            with Image.open(io.BytesIO(result)) as im:
                buf=io.BytesIO();im.save(buf,format='PNG',**png_options(hint));result=buf.getvalue()
        if not cache.exists():
            if args.cached_only:raise ValueError('required cache missing')
            np.savez_compressed(cache,source=decode(source),reference=decode(base),result=decode(result),
                                source_mask=cloth.mask(decode(source)),reference_mask=cloth.mask(decode(base)),
                                result_mask=cloth.mask(decode(result)),pose=pose)
        data=np.load(cache)
        if not np.array_equal(data['source'],decode(source)):raise ValueError('cache source mismatch; use a fresh replay directory')
        masks=iter([data['source_mask'],data['result_mask']]+([data['reference_mask']] if source!=base else []))
        original_mask=getattr(cloth,'mask');cloth.mask=lambda _:next(masks)
        image=cloth.protect(source,result,base,underlayer_data=base if args.base_underlayer else None);cloth.mask=original_mask
        previous=image
        (out/f'round-{index+1}.png').write_bytes(image)
        Image.fromarray(data['result_mask']).save(out/f'round-{index+1}-mask.png')
        for column,(label,a) in enumerate([('SOURCE',data['source']),('GENERATED',data['result']),('COMPOSITE',decode(image))]):
            im=Image.fromarray(a).crop((0,550,a.shape[1],950));im.thumbnail((246,290))
            overview.paste(im,(column*250,index*320+25),im);draw.text((column*250+5,index*320+5),f'{index+1} {label}',fill='black')
        print(f'cached round {index+1}',flush=True)
    overview.save(out/'waist-comparison.jpg',quality=95)
    (out/'replay.json').write_text(json.dumps({'chain':args.chain,'cached_only':args.cached_only,'base_underlayer':args.base_underlayer,'background_from_raw':args.background_from_raw,'generation_calls':0}))

if __name__=='__main__':main()
