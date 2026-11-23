# One-shot job that imports the road network into PostGIS (see import_roads.py).
FROM python:3.12-slim

WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY import_roads.py ./

# The OSM download cache is mounted at /data/cache so the import can run offline.
ENTRYPOINT ["python", "import_roads.py", "--cache-dir", "/data/cache"]
CMD ["--if-empty"]
