FROM python:3.13-slim
WORKDIR /lab
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY app.py engine.py ./
COPY static ./static
USER 10001:10001
EXPOSE 8000
CMD ["python","-B","app.py","--host","0.0.0.0"]
